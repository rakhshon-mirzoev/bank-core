package service_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"math/big"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
	"github.com/rakhshon-mirzoev/bank-core/internal/ledger/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/ledger/repository"
	"github.com/rakhshon-mirzoev/bank-core/internal/ledger/service"
	"github.com/rakhshon-mirzoev/bank-core/internal/testutil/pgtest"
)

var env *pgtest.Env

func TestMain(m *testing.M) {
	startCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	var err error
	env, err = pgtest.Start(startCtx)
	cancel()
	if err != nil {
		log.Fatalf("start test postgres: %v", err)
	}

	code := m.Run()

	if err := env.Close(context.Background()); err != nil {
		log.Printf("close test postgres: %v", err)
	}
	os.Exit(code)
}

type fixture struct {
	pool      *pgxpool.Pool
	svc       *service.LedgerService
	accountID int64
	customer  int64
	cash      int64
}

func setup(t *testing.T) fixture {
	t.Helper()
	ctx := context.Background()
	pool := pgtest.NewPool(t, env.AppDSN)
	svc := service.NewLedgerService(repository.NewLedgerRepository(pool), postgres.NewTxManager(pool))

	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000_000))
	if err != nil {
		t.Fatal(err)
	}
	inn := fmt.Sprintf("%09d", n.Int64())

	f := fixture{pool: pool, svc: svc}
	var customerID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO customers (first_name, last_name, inn) VALUES ('Test', 'Ledger', $1) RETURNING id`, inn,
	).Scan(&customerID); err != nil {
		t.Fatalf("insert customer: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO accounts (account_number, customer_id, currency_code) VALUES ($1, $2, 'TJS') RETURNING id`,
		rand.Text(), customerID,
	).Scan(&f.accountID); err != nil {
		t.Fatalf("insert account: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO ledger_accounts (code, name, account_type, normal_side, currency_code, customer_account_id)
		VALUES ($1, 'test', 'customer', 'credit', 'TJS', $2)`,
		fmt.Sprintf("customer:%d", f.accountID), f.accountID,
	); err != nil {
		t.Fatalf("insert ledger account: %v", err)
	}

	if f.cash, err = svc.SystemAccountID(ctx, model.AccountTypeCash, "TJS"); err != nil {
		t.Fatalf("cash account: %v", err)
	}
	if f.customer, err = svc.CustomerAccountID(ctx, f.accountID); err != nil {
		t.Fatalf("customer account: %v", err)
	}
	return f
}

func (f fixture) newDeposit(t *testing.T, amount int64) int64 {
	t.Helper()
	var id int64
	if err := f.pool.QueryRow(context.Background(), `
		INSERT INTO financial_operations (operation_type, destination_account_id, source_amount_minor, destination_amount_minor)
		VALUES ('deposit', $1, $2, $2) RETURNING id`,
		f.accountID, amount,
	).Scan(&id); err != nil {
		t.Fatalf("insert operation: %v", err)
	}
	return id
}

func (f fixture) deposit(amount int64) []model.Entry {
	return []model.Entry{
		{LedgerAccountID: f.cash, Side: model.SideDebit, AmountMinor: amount},
		{LedgerAccountID: f.customer, Side: model.SideCredit, AmountMinor: amount},
	}
}

func (f fixture) balance(t *testing.T) int64 {
	t.Helper()
	var b int64
	if err := f.pool.QueryRow(context.Background(),
		`SELECT balance_minor_units FROM accounts WHERE id = $1`, f.accountID,
	).Scan(&b); err != nil {
		t.Fatalf("read balance: %v", err)
	}
	return b
}

func (f fixture) ledgerBalance(t *testing.T) int64 {
	t.Helper()
	var b int64
	if err := f.pool.QueryRow(context.Background(), `
		SELECT coalesce(sum(CASE WHEN side = 'credit' THEN amount_minor ELSE -amount_minor END), 0)
		FROM ledger_entries WHERE ledger_account_id = $1`, f.customer,
	).Scan(&b); err != nil {
		t.Fatalf("read ledger balance: %v", err)
	}
	return b
}

func (f fixture) transactionsFor(t *testing.T, operationID int64) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM ledger_transactions WHERE financial_operation_id = $1`, operationID,
	).Scan(&n); err != nil {
		t.Fatalf("count transactions: %v", err)
	}
	return n
}

func TestPostDeposit(t *testing.T) {
	f := setup(t)
	op := f.newDeposit(t, 10000)

	txID, err := f.svc.Post(context.Background(), op, f.deposit(10000))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	if txID == 0 {
		t.Fatal("expected transaction id")
	}
	if got := f.balance(t); got != 10000 {
		t.Fatalf("balance = %d, want 10000", got)
	}
	if got := f.ledgerBalance(t); got != 10000 {
		t.Fatalf("ledger balance = %d, want 10000", got)
	}
}

func TestPostUnbalancedRollsBack(t *testing.T) {
	f := setup(t)
	op := f.newDeposit(t, 10000)
	entries := f.deposit(10000)
	entries[1].AmountMinor = 9999

	_, err := f.svc.Post(context.Background(), op, entries)
	if !errors.Is(err, model.ErrUnbalanced) {
		t.Fatalf("got %v, want ErrUnbalanced", err)
	}
	if n := f.transactionsFor(t, op); n != 0 {
		t.Fatalf("transactions = %d, want 0", n)
	}
	if got := f.balance(t); got != 0 {
		t.Fatalf("balance = %d, want 0", got)
	}
}

func TestPostTwiceRejected(t *testing.T) {
	f := setup(t)
	op := f.newDeposit(t, 500)
	ctx := context.Background()

	if _, err := f.svc.Post(ctx, op, f.deposit(500)); err != nil {
		t.Fatalf("first post: %v", err)
	}
	if _, err := f.svc.Post(ctx, op, f.deposit(500)); !errors.Is(err, model.ErrAlreadyPosted) {
		t.Fatalf("got %v, want ErrAlreadyPosted", err)
	}
	if got := f.balance(t); got != 500 {
		t.Fatalf("balance = %d, want 500", got)
	}
}

func TestPostInsufficientFundsRollsBack(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if _, err := f.svc.Post(ctx, f.newDeposit(t, 100), f.deposit(100)); err != nil {
		t.Fatalf("deposit: %v", err)
	}

	op := f.newDeposit(t, 500)
	withdraw := []model.Entry{
		{LedgerAccountID: f.customer, Side: model.SideDebit, AmountMinor: 500},
		{LedgerAccountID: f.cash, Side: model.SideCredit, AmountMinor: 500},
	}
	if _, err := f.svc.Post(ctx, op, withdraw); !errors.Is(err, model.ErrInsufficientFunds) {
		t.Fatalf("got %v, want ErrInsufficientFunds", err)
	}
	if n := f.transactionsFor(t, op); n != 0 {
		t.Fatalf("transactions = %d, want 0", n)
	}
	if got := f.balance(t); got != 100 {
		t.Fatalf("balance = %d, want 100", got)
	}
}

func TestPostUnknownAccount(t *testing.T) {
	f := setup(t)
	entries := f.deposit(100)
	entries[0].LedgerAccountID = 999_999_999

	if _, err := f.svc.Post(context.Background(), f.newDeposit(t, 100), entries); !errors.Is(err, model.ErrAccountNotFound) {
		t.Fatalf("got %v, want ErrAccountNotFound", err)
	}
}

func TestSystemAccountIDRejectsCustomerType(t *testing.T) {
	f := setup(t)
	if _, err := f.svc.SystemAccountID(context.Background(), "customer", "TJS"); !errors.Is(err, model.ErrAccountNotFound) {
		t.Fatalf("got %v, want ErrAccountNotFound", err)
	}
}

func TestTriggerRejectsUnbalancedBypassingService(t *testing.T) {
	f := setup(t)
	op := f.newDeposit(t, 100)
	repo := repository.NewLedgerRepository(f.pool)

	err := postgres.NewTxManager(f.pool).WithinTx(context.Background(), func(ctx context.Context) error {
		txID, err := repo.CreateTransaction(ctx, op)
		if err != nil {
			return err
		}
		return repo.InsertEntry(ctx, txID, model.Entry{LedgerAccountID: f.cash, Side: model.SideDebit, AmountMinor: 100})
	})
	if err == nil {
		t.Fatal("expected commit to fail on unbalanced transaction")
	}
	if n := f.transactionsFor(t, op); n != 0 {
		t.Fatalf("transactions = %d, want 0", n)
	}
}

func TestConcurrentDepositsKeepInvariant(t *testing.T) {
	f := setup(t)
	const workers, amount = 50, 100

	ops := make([]int64, workers)
	for i := range ops {
		ops[i] = f.newDeposit(t, amount)
	}

	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for _, op := range ops {
		wg.Go(func() {
			if _, err := f.svc.Post(context.Background(), op, f.deposit(amount)); err != nil {
				errs <- err
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("post: %v", err)
	}

	want := int64(workers * amount)
	if got := f.balance(t); got != want {
		t.Fatalf("balance = %d, want %d", got, want)
	}
	if got := f.ledgerBalance(t); got != want {
		t.Fatalf("ledger balance = %d, want %d", got, want)
	}
}
