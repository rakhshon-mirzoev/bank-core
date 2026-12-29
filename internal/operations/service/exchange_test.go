package service_test

import (
	"context"
	"crypto/rand"
	"errors"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	accountrepository "github.com/rakhshon-mirzoev/bank-core/internal/accounts/repository"
	accountservice "github.com/rakhshon-mirzoev/bank-core/internal/accounts/service"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/repository"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/service"
	"github.com/rakhshon-mirzoev/bank-core/internal/testutil/pgtest"
)

func exchangeService(pool *pgxpool.Pool) *service.ExchangeService {
	return service.NewExchangeService(repository.NewOperationRepository(pool), newLedger(pool), postgres.NewTxManager(pool))
}

// открывает тому же клиенту ещё один счёт
func secondAccount(t *testing.T, pool *pgxpool.Pool, owner testAccount, currency string) testAccount {
	t.Helper()
	accounts := accountservice.NewAccountService(accountrepository.NewAccountRepository(pool), postgres.NewTxManager(pool))
	acc, err := accounts.OpenAccount(context.Background(), owner.customerID, currency)
	if err != nil {
		t.Fatalf("open %s account: %v", currency, err)
	}
	return testAccount{id: acc.ID, customerID: owner.customerID, userID: owner.userID, number: acc.AccountNumber}
}

func exchange(from, to testAccount, amount int64) service.ExchangeInput {
	return service.ExchangeInput{
		UserID:               from.userID,
		IdempotencyKey:       rand.Text(),
		CustomerID:           from.customerID,
		SourceAccountID:      from.id,
		DestinationAccountID: to.id,
		AmountMinor:          amount,
	}
}

func TestExchangeThereAndBack(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	tjs := fundedAccount(t, pool, 500000)
	usd := secondAccount(t, pool, tjs, "USD")
	svc := exchangeService(pool)

	ex, err := svc.Exchange(context.Background(), exchange(tjs, usd, 106000))
	if err != nil {
		t.Fatalf("Exchange() error = %v", err)
	}
	if ex.DestinationAmountMinor != 10000 || ex.Rate != "10.6" {
		t.Errorf("unexpected exchange: %+v", ex)
	}
	assertBalance(t, pool, tjs, 394000)
	assertBalance(t, pool, usd, 10000)

	var entries int
	if err := pool.QueryRow(context.Background(), `
		SELECT count(*) FROM ledger_entries e
		JOIN ledger_transactions t ON t.id = e.ledger_transaction_id
		WHERE t.financial_operation_id = $1`, ex.ID).Scan(&entries); err != nil {
		t.Fatalf("count entries: %v", err)
	}
	if entries != 4 {
		t.Errorf("entries = %d, want 4", entries)
	}

	ex, err = svc.Exchange(context.Background(), exchange(usd, tjs, 10000))
	if err != nil {
		t.Fatalf("Exchange() back error = %v", err)
	}
	if ex.DestinationAmountMinor != 105000 || ex.Rate != "10.5" {
		t.Errorf("unexpected exchange back: %+v", ex)
	}
	assertBalance(t, pool, tjs, 499000)
	assertBalance(t, pool, usd, 0)
}

func TestExchangeRejected(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	ali, vali := fundedAccount(t, pool, 10000), fundedAccount(t, pool, 10000)
	aliUSD, aliRUB := secondAccount(t, pool, ali, "USD"), secondAccount(t, pool, ali, "RUB")
	aliTJS := secondAccount(t, pool, ali, "TJS")
	valiUSD := secondAccount(t, pool, vali, "USD")
	blocked := secondAccount(t, pool, ali, "USD")
	if _, err := pool.Exec(context.Background(), `UPDATE accounts SET status = 'blocked' WHERE id = $1`, blocked.id); err != nil {
		t.Fatal(err)
	}
	// Али пытается списать со счёта Вали
	stolen := exchange(vali, aliUSD, 1000)
	stolen.CustomerID = ali.customerID

	tests := []struct {
		name string
		in   service.ExchangeInput
		want error
	}{
		{"zero amount", exchange(ali, aliUSD, 0), model.ErrInvalidAmount},
		{"same account", exchange(ali, ali, 1000), model.ErrSameAccount},
		{"someone else's source", stolen, model.ErrAccountNotFound},
		{"someone else's destination", exchange(ali, valiUSD, 1000), model.ErrAccountNotFound},
		{"blocked account", exchange(ali, blocked, 1000), model.ErrAccountInactive},
		{"both TJS", exchange(ali, aliTJS, 1000), model.ErrUnsupportedPair},
		{"no TJS", exchange(aliUSD, aliRUB, 1000), model.ErrUnsupportedPair},
		{"too small", exchange(ali, aliUSD, 10), model.ErrAmountTooSmall},
		{"insufficient funds", exchange(ali, aliUSD, 10001), model.ErrInsufficientFunds},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := exchangeService(pool).Exchange(context.Background(), tt.in); !errors.Is(err, tt.want) {
				t.Fatalf("Exchange() error = %v, want %v", err, tt.want)
			}
			assertBalance(t, pool, ali, 10000)
			assertBalance(t, pool, vali, 10000)
			assertBalance(t, pool, aliUSD, 0)
		})
	}

	if _, err := pool.Exec(context.Background(), `UPDATE customers SET status = 'blocked' WHERE id = $1`, ali.customerID); err != nil {
		t.Fatal(err)
	}
	if _, err := exchangeService(pool).Exchange(context.Background(), exchange(ali, aliUSD, 1000)); !errors.Is(err, model.ErrCustomerInactive) {
		t.Errorf("blocked customer: error = %v, want ErrCustomerInactive", err)
	}
}

func TestExchangeRepeatedKey(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	tjs := fundedAccount(t, pool, 500000)
	usd := secondAccount(t, pool, tjs, "USD")
	svc := exchangeService(pool)
	in := exchange(tjs, usd, 106000)

	ids := make([]int64, 20)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Go(func() {
			ex, err := svc.Exchange(context.Background(), in)
			if err != nil {
				t.Errorf("Exchange() error = %v", err)
			}
			ids[i] = ex.ID
		})
	}
	wg.Wait()
	for _, id := range ids {
		if id == 0 || id != ids[0] {
			t.Fatalf("exchange ids = %v, want the same id", ids)
		}
	}
	assertBalance(t, pool, tjs, 394000)
	assertBalance(t, pool, usd, 10000)

	in.AmountMinor = 53000
	if _, err := svc.Exchange(context.Background(), in); !errors.Is(err, model.ErrIdempotencyKeyReused) {
		t.Errorf("changed amount: error = %v, want ErrIdempotencyKeyReused", err)
	}

	vali := fundedAccount(t, pool, 0)
	tr := transfer(tjs, vali, 100)
	if _, err := transferService(pool).Transfer(context.Background(), tr); err != nil {
		t.Fatalf("Transfer() error = %v", err)
	}
	in = exchange(tjs, usd, 100)
	in.IdempotencyKey = tr.IdempotencyKey
	if _, err := svc.Exchange(context.Background(), in); !errors.Is(err, model.ErrIdempotencyKeyReused) {
		t.Errorf("key of a transfer: error = %v, want ErrIdempotencyKeyReused", err)
	}
}

func TestOppositeExchangesDoNotDeadlock(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	tjs := fundedAccount(t, pool, 1000000)
	usd := secondAccount(t, pool, tjs, "USD")
	svc := exchangeService(pool)
	if _, err := svc.Exchange(context.Background(), exchange(tjs, usd, 530000)); err != nil {
		t.Fatalf("Exchange() error = %v", err)
	}

	var wg sync.WaitGroup
	for range 20 {
		for _, in := range []service.ExchangeInput{exchange(tjs, usd, 1060), exchange(usd, tjs, 100)} {
			wg.Go(func() {
				if _, err := svc.Exchange(context.Background(), in); err != nil {
					t.Errorf("Exchange() error = %v", err)
				}
			})
		}
	}
	wg.Wait()
	assertBalance(t, pool, tjs, 469800)
	assertBalance(t, pool, usd, 50000)
}
