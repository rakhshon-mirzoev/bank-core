package service_test

import (
	"context"
	"crypto/rand"
	"errors"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/repository"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/service"
	"github.com/rakhshon-mirzoev/bank-core/internal/testutil/pgtest"
)

type testAccount struct {
	id, customerID, userID int64
	number                 string
}

// открывает счёт и кладёт на него деньги
func fundedAccount(t *testing.T, pool *pgxpool.Pool, amount int64) testAccount {
	t.Helper()
	acc := testAccount{id: openAccount(t, pool)}
	if err := pool.QueryRow(context.Background(),
		`SELECT customer_id, account_number FROM accounts WHERE id = $1`, acc.id,
	).Scan(&acc.customerID, &acc.number); err != nil {
		t.Fatalf("read account: %v", err)
	}
	if err := pool.QueryRow(context.Background(), `
	INSERT INTO users (email, password_hash, role, customer_id)
	VALUES ($1, 'x', 'customer', $2) RETURNING id`,
		rand.Text()+"@test.local", acc.customerID,
	).Scan(&acc.userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if amount > 0 {
		if _, err := newService(pool, newLedger(pool)).Deposit(context.Background(), depositInput(newAdmin(t, pool), acc.id, amount)); err != nil {
			t.Fatalf("deposit: %v", err)
		}
	}
	return acc
}

func transferService(pool *pgxpool.Pool) *service.TransferService {
	return service.NewTransferService(repository.NewOperationRepository(pool), newLedger(pool), newOutbox(pool), postgres.NewTxManager(pool))
}

func transfer(from, to testAccount, amount int64) service.TransferInput {
	return service.TransferInput{
		UserID:            from.userID,
		IdempotencyKey:    rand.Text(),
		CustomerID:        from.customerID,
		SourceAccountID:   from.id,
		DestinationNumber: to.number,
		AmountMinor:       amount,
	}
}

func assertBalance(t *testing.T, pool *pgxpool.Pool, acc testAccount, want int64) {
	t.Helper()
	var got int64
	if err := pool.QueryRow(context.Background(),
		`SELECT balance_minor_units FROM accounts WHERE id = $1`, acc.id).Scan(&got); err != nil {
		t.Fatalf("read balance: %v", err)
	}
	if got != want {
		t.Errorf("balance of %d = %d, want %d", acc.id, got, want)
	}
}

func TestTransfer(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	ali, vali := fundedAccount(t, pool, 10000), fundedAccount(t, pool, 0)

	op, err := transferService(pool).Transfer(context.Background(), transfer(ali, vali, 3000))
	if err != nil {
		t.Fatalf("Transfer() error = %v", err)
	}
	if op.Type != model.TypeInternalTransfer || op.SourceAccountID == nil || *op.SourceAccountID != ali.id {
		t.Errorf("unexpected operation: %+v", op)
	}
	assertBalance(t, pool, ali, 7000)
	assertBalance(t, pool, vali, 3000)
}

func TestTransferRejected(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	ali, vali := fundedAccount(t, pool, 100), fundedAccount(t, pool, 100)
	blocked := fundedAccount(t, pool, 0)
	if _, err := pool.Exec(context.Background(), `UPDATE accounts SET status = 'blocked' WHERE id = $1`, blocked.id); err != nil {
		t.Fatal(err)
	}
	// Вали пытается списать со счёта Али
	stolen := transfer(ali, vali, 50)
	stolen.CustomerID = vali.customerID

	tests := []struct {
		name string
		in   service.TransferInput
		want error
	}{
		{"zero amount", transfer(ali, vali, 0), model.ErrInvalidAmount},
		{"someone else's account", stolen, model.ErrAccountNotFound},
		{"unknown recipient", transfer(ali, testAccount{number: "NOPE"}, 50), model.ErrRecipientNotFound},
		{"same account", transfer(ali, ali, 50), model.ErrSameAccount},
		{"blocked recipient", transfer(ali, blocked, 50), model.ErrRecipientInactive},
		{"insufficient funds", transfer(ali, vali, 101), model.ErrInsufficientFunds},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := transferService(pool).Transfer(context.Background(), tt.in); !errors.Is(err, tt.want) {
				t.Fatalf("Transfer() error = %v, want %v", err, tt.want)
			}
			assertBalance(t, pool, ali, 100)
			assertBalance(t, pool, vali, 100)
		})
	}
}

func TestOppositeTransfersDoNotDeadlock(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	ali, vali := fundedAccount(t, pool, 10000), fundedAccount(t, pool, 10000)
	svc := transferService(pool)

	var wg sync.WaitGroup
	for range 50 {
		for _, in := range []service.TransferInput{transfer(ali, vali, 100), transfer(vali, ali, 100)} {
			wg.Go(func() {
				if _, err := svc.Transfer(context.Background(), in); err != nil {
					t.Errorf("Transfer() error = %v", err)
				}
			})
		}
	}
	wg.Wait()
	assertBalance(t, pool, ali, 10000)
	assertBalance(t, pool, vali, 10000)
}

func TestTransferRepeatedKey(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	ali, vali := fundedAccount(t, pool, 10000), fundedAccount(t, pool, 0)
	svc := transferService(pool)
	in := transfer(ali, vali, 3000)

	ids := make([]int64, 20)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Go(func() {
			op, err := svc.Transfer(context.Background(), in)
			if err != nil {
				t.Errorf("Transfer() error = %v", err)
			}
			ids[i] = op.ID
		})
	}
	wg.Wait()

	for _, id := range ids {
		if id == 0 || id != ids[0] {
			t.Fatalf("operation ids = %v, want the same id", ids)
		}
	}
	assertBalance(t, pool, ali, 7000)
	assertBalance(t, pool, vali, 3000)
}

func TestTransferKeyReusedWithDifferentAmount(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	ali, vali := fundedAccount(t, pool, 10000), fundedAccount(t, pool, 0)
	svc := transferService(pool)
	in := transfer(ali, vali, 3000)
	if _, err := svc.Transfer(context.Background(), in); err != nil {
		t.Fatalf("Transfer() error = %v", err)
	}

	in.AmountMinor = 5000
	if _, err := svc.Transfer(context.Background(), in); !errors.Is(err, model.ErrIdempotencyKeyReused) {
		t.Fatalf("Transfer() error = %v, want ErrIdempotencyKeyReused", err)
	}
	assertBalance(t, pool, ali, 7000)
}

func TestTransferFailedAttemptReleasesKey(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	ali, vali := fundedAccount(t, pool, 0), fundedAccount(t, pool, 0)
	svc := transferService(pool)
	in := transfer(ali, vali, 3000)
	if _, err := svc.Transfer(context.Background(), in); !errors.Is(err, model.ErrInsufficientFunds) {
		t.Fatalf("Transfer() error = %v, want ErrInsufficientFunds", err)
	}

	if _, err := newService(pool, newLedger(pool)).Deposit(context.Background(), depositInput(newAdmin(t, pool), ali.id, 3000)); err != nil {
		t.Fatalf("deposit: %v", err)
	}
	if _, err := svc.Transfer(context.Background(), in); err != nil {
		t.Fatalf("Transfer() after deposit error = %v", err)
	}
	assertBalance(t, pool, vali, 3000)
}

func TestTransferRejectsBlockedCustomer(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	ali, vali := fundedAccount(t, pool, 1000), fundedAccount(t, pool, 1000)
	if _, err := pool.Exec(context.Background(),
		`UPDATE customers SET status = 'blocked' WHERE id = $1`, ali.customerID); err != nil {
		t.Fatalf("block customer: %v", err)
	}
	svc := transferService(pool)

	if _, err := svc.Transfer(context.Background(), transfer(ali, vali, 100)); !errors.Is(err, model.ErrCustomerInactive) {
		t.Errorf("transfer from blocked: error = %v, want ErrCustomerInactive", err)
	}
	if _, err := svc.Transfer(context.Background(), transfer(vali, ali, 100)); !errors.Is(err, model.ErrRecipientInactive) {
		t.Errorf("transfer to blocked: error = %v, want ErrRecipientInactive", err)
	}
	assertBalance(t, pool, ali, 1000)
	assertBalance(t, pool, vali, 1000)
}

func TestTransferAddsOutboxEvent(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	ali, vali := fundedAccount(t, pool, 10000), fundedAccount(t, pool, 0)
	svc := transferService(pool)
	in := transfer(ali, vali, 3000)

	op, err := svc.Transfer(context.Background(), in)
	if err != nil {
		t.Fatalf("Transfer() error = %v", err)
	}
	// Повтор с тем же ключом не должен создать второе письмо.
	if _, err := svc.Transfer(context.Background(), in); err != nil {
		t.Fatalf("repeated Transfer() error = %v", err)
	}
	// Отклонённый перевод не должен оставить письма.
	if _, err := svc.Transfer(context.Background(), transfer(ali, vali, 7001)); !errors.Is(err, model.ErrInsufficientFunds) {
		t.Fatalf("Transfer() error = %v, want ErrInsufficientFunds", err)
	}

	rows, err := pool.Query(context.Background(), `
		SELECT payload FROM outbox
		WHERE event_type = $1 AND (payload->>'customer_id')::bigint = $2 AND sent_at IS NULL
			AND message_key = payload->>'customer_id'`,
		model.EventTransferReceived, vali.customerID)
	if err != nil {
		t.Fatalf("read outbox: %v", err)
	}
	events, err := pgx.CollectRows(rows, pgx.RowTo[model.TransferReceived])
	if err != nil {
		t.Fatalf("collect events: %v", err)
	}
	want := model.TransferReceived{OperationID: op.ID, CustomerID: vali.customerID, AmountMinor: 3000, CurrencyCode: "TJS"}
	if len(events) != 1 || events[0] != want {
		t.Errorf("events = %+v, want one %+v", events, want)
	}
}

type brokenOutbox struct{}

func (brokenOutbox) Add(context.Context, string, string, any) error {
	return errors.New("outbox is down")
}

func TestTransferRollsBackWithoutOutboxEvent(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	ali, vali := fundedAccount(t, pool, 10000), fundedAccount(t, pool, 0)
	svc := service.NewTransferService(repository.NewOperationRepository(pool), newLedger(pool), brokenOutbox{}, postgres.NewTxManager(pool))

	if _, err := svc.Transfer(context.Background(), transfer(ali, vali, 3000)); err == nil {
		t.Fatal("Transfer() must fail when the event is not saved")
	}
	assertBalance(t, pool, ali, 10000)
	assertBalance(t, pool, vali, 0)
}
