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

	accountrepository "github.com/rakhshon-mirzoev/bank-core/internal/accounts/repository"
	accountservice "github.com/rakhshon-mirzoev/bank-core/internal/accounts/service"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
	ledgermodel "github.com/rakhshon-mirzoev/bank-core/internal/ledger/model"
	ledgerrepository "github.com/rakhshon-mirzoev/bank-core/internal/ledger/repository"
	ledgerservice "github.com/rakhshon-mirzoev/bank-core/internal/ledger/service"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/repository"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/service"
	outboxrepository "github.com/rakhshon-mirzoev/bank-core/internal/outbox/repository"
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
		log.Printf("stop test postgres: %v", err)
	}
	os.Exit(code)
}

func newOutbox(pool *pgxpool.Pool) *outboxrepository.OutboxRepository {
	return outboxrepository.NewOutboxRepository(pool)
}

func newLedger(pool *pgxpool.Pool) *ledgerservice.LedgerService {
	return ledgerservice.NewLedgerService(ledgerrepository.NewLedgerRepository(pool), postgres.NewTxManager(pool))
}

func newService(pool *pgxpool.Pool, ledger service.Ledger) *service.DepositService {
	return service.NewDepositService(repository.NewOperationRepository(pool), ledger, postgres.NewTxManager(pool))
}

func openAccount(t *testing.T, pool *pgxpool.Pool) int64 {
	t.Helper()
	ctx := context.Background()

	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000_000))
	if err != nil {
		t.Fatalf("generate INN: %v", err)
	}
	var customerID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO customers (first_name, last_name, inn) VALUES ('Test', 'Deposit', $1) RETURNING id`,
		fmt.Sprintf("%09d", n.Int64()),
	).Scan(&customerID); err != nil {
		t.Fatalf("insert customer: %v", err)
	}

	accounts := accountservice.NewAccountService(accountrepository.NewAccountRepository(pool), postgres.NewTxManager(pool))
	acc, err := accounts.OpenAccount(ctx, customerID, "TJS")
	if err != nil {
		t.Fatalf("open account: %v", err)
	}
	return acc.ID
}

func newAdmin(t *testing.T, pool *pgxpool.Pool) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(),
		`INSERT INTO users (email, password_hash, role) VALUES ($1, 'x', 'admin') RETURNING id`,
		rand.Text()+"@test.local",
	).Scan(&id); err != nil {
		t.Fatalf("insert admin: %v", err)
	}
	return id
}

func depositInput(adminID, accountID, amount int64) service.DepositInput {
	return service.DepositInput{
		UserID:         adminID,
		IdempotencyKey: rand.Text(),
		AccountID:      accountID,
		AmountMinor:    amount,
	}
}

func assertState(t *testing.T, pool *pgxpool.Pool, accountID, wantBalance int64, wantOperations int) {
	t.Helper()
	var balance, ledgerBalance int64
	var operations int
	if err := pool.QueryRow(context.Background(), `
		SELECT a.balance_minor_units,
			(SELECT coalesce(sum(CASE WHEN e.side = 'credit' THEN e.amount_minor ELSE -e.amount_minor END), 0)::bigint
				FROM ledger_entries e
				JOIN ledger_accounts la ON la.id = e.ledger_account_id
				WHERE la.customer_account_id = a.id),
			(SELECT count(*) FROM financial_operations WHERE destination_account_id = a.id)
		FROM accounts a WHERE a.id = $1`, accountID,
	).Scan(&balance, &ledgerBalance, &operations); err != nil {
		t.Fatalf("read state: %v", err)
	}
	if balance != wantBalance || ledgerBalance != wantBalance {
		t.Errorf("balance = %d, ledger = %d, want %d", balance, ledgerBalance, wantBalance)
	}
	if operations != wantOperations {
		t.Errorf("operations = %d, want %d", operations, wantOperations)
	}
}

func TestDeposit(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	accountID := openAccount(t, pool)

	op, err := newService(pool, newLedger(pool)).Deposit(context.Background(), depositInput(newAdmin(t, pool), accountID, 10000))
	if err != nil {
		t.Fatalf("Deposit() error = %v", err)
	}
	if op.ID == 0 || op.CreatedAt.IsZero() || op.Type != model.TypeDeposit || op.Status != model.StatusCompleted ||
		op.DestinationAccountID != accountID || op.AmountMinor != 10000 || op.CurrencyCode != "TJS" {
		t.Errorf("unexpected operation: %+v", op)
	}
	assertState(t, pool, accountID, 10000, 1)
}

func TestDepositRejectsInvalidAmount(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	accountID := openAccount(t, pool)
	svc := newService(pool, newLedger(pool))
	adminID := newAdmin(t, pool)

	for _, amount := range []int64{0, -1, ledgermodel.MaxAmountMinor + 1} {
		if _, err := svc.Deposit(context.Background(), depositInput(adminID, accountID, amount)); !errors.Is(err, model.ErrInvalidAmount) {
			t.Errorf("Deposit(%d) error = %v, want ErrInvalidAmount", amount, err)
		}
	}
	assertState(t, pool, accountID, 0, 0)
}

func TestDepositRejectsUnknownAccount(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)

	_, err := newService(pool, newLedger(pool)).Deposit(context.Background(), depositInput(newAdmin(t, pool), 1<<62, 100))
	if !errors.Is(err, model.ErrAccountNotFound) {
		t.Fatalf("Deposit() error = %v, want ErrAccountNotFound", err)
	}
}

func TestDepositRejectsInactiveAccount(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)

	for _, status := range []string{"blocked", "closed"} {
		t.Run(status, func(t *testing.T) {
			accountID := openAccount(t, pool)
			if _, err := pool.Exec(context.Background(),
				`UPDATE accounts SET status = $1 WHERE id = $2`, status, accountID); err != nil {
				t.Fatalf("set status: %v", err)
			}
			_, err := newService(pool, newLedger(pool)).Deposit(context.Background(), depositInput(newAdmin(t, pool), accountID, 100))
			if !errors.Is(err, model.ErrAccountInactive) {
				t.Fatalf("Deposit() error = %v, want ErrAccountInactive", err)
			}
			assertState(t, pool, accountID, 0, 0)
		})
	}
}

// failAfterPost проводит операцию по-настоящему и затем возвращает ошибку.
type failAfterPost struct{ service.Ledger }

var errAfterPost = errors.New("intentional failure")

func (l failAfterPost) Post(ctx context.Context, operationID int64, entries []ledgermodel.Entry) (int64, error) {
	if _, err := l.Ledger.Post(ctx, operationID, entries); err != nil {
		return 0, err
	}
	return 0, errAfterPost
}

func TestDepositRollsBackEverything(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	accountID := openAccount(t, pool)

	_, err := newService(pool, failAfterPost{newLedger(pool)}).Deposit(context.Background(), depositInput(newAdmin(t, pool), accountID, 100))
	if !errors.Is(err, errAfterPost) {
		t.Fatalf("Deposit() error = %v, want errAfterPost", err)
	}
	assertState(t, pool, accountID, 0, 0)
}

func TestConcurrentDeposits(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	accountID := openAccount(t, pool)
	svc := newService(pool, newLedger(pool))

	adminID := newAdmin(t, pool)

	const workers, amount = 50, 100
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			if _, err := svc.Deposit(context.Background(), depositInput(adminID, accountID, amount)); err != nil {
				t.Errorf("Deposit() error = %v", err)
			}
		})
	}
	wg.Wait()
	assertState(t, pool, accountID, workers*amount, workers)
}

func TestDepositRepeatedKey(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	accountID := openAccount(t, pool)
	svc := newService(pool, newLedger(pool))
	in := depositInput(newAdmin(t, pool), accountID, 100)

	first, err := svc.Deposit(context.Background(), in)
	if err != nil {
		t.Fatalf("Deposit() error = %v", err)
	}
	second, err := svc.Deposit(context.Background(), in)
	if err != nil {
		t.Fatalf("repeated Deposit() error = %v", err)
	}
	if second.ID != first.ID {
		t.Errorf("repeated operation id = %d, want %d", second.ID, first.ID)
	}
	assertState(t, pool, accountID, 100, 1)

	in.AmountMinor = 200
	if _, err := svc.Deposit(context.Background(), in); !errors.Is(err, model.ErrIdempotencyKeyReused) {
		t.Fatalf("Deposit() error = %v, want ErrIdempotencyKeyReused", err)
	}
	assertState(t, pool, accountID, 100, 1)
}
