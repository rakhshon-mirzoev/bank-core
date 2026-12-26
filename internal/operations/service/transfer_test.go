package service_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/repository"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/service"
	"github.com/rakhshon-mirzoev/bank-core/internal/testutil/pgtest"
)

type testAccount struct {
	id, customerID int64
	number         string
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
	if amount > 0 {
		if _, err := newService(pool, newLedger(pool)).Deposit(context.Background(), acc.id, amount); err != nil {
			t.Fatalf("deposit: %v", err)
		}
	}
	return acc
}

func transferService(pool *pgxpool.Pool) *service.TransferService {
	return service.NewTransferService(repository.NewOperationRepository(pool), newLedger(pool), postgres.NewTxManager(pool))
}

func transfer(from, to testAccount, amount int64) service.TransferInput {
	return service.TransferInput{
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
