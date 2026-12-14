package service_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rakhshon-mirzoev/bank-core/internal/accounts/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/accounts/repository"
	"github.com/rakhshon-mirzoev/bank-core/internal/accounts/service"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
)

func newService(pool *pgxpool.Pool) *service.AccountService {
	return service.NewAccountService(repository.NewAccountRepository(pool), postgres.NewTxManager(pool))
}

func TestOpenAccount(t *testing.T) {
	pool := testPool(t)
	customerID := createCustomer(t, pool, "active")

	created, err := newService(pool).OpenAccount(context.Background(), customerID, "TJS")
	if err != nil {
		t.Fatalf("OpenAccount() error = %v", err)
	}

	if created.ID == 0 {
		t.Fatal("OpenAccount() returned account with zero ID")
	}
	if created.CustomerID != customerID {
		t.Errorf("CustomerID = %d, want %d", created.CustomerID, customerID)
	}
	if created.AccountNumber == "" {
		t.Error("AccountNumber is empty")
	}
	if created.CurrencyCode != "TJS" {
		t.Errorf("CurrencyCode = %q, want TJS", created.CurrencyCode)
	}
	if created.Status != "active" {
		t.Errorf("Status = %q, want active", created.Status)
	}
	if created.BalanceMinorUnits != 0 {
		t.Errorf("BalanceMinorUnits = %d, want 0", created.BalanceMinorUnits)
	}
	if created.CreatedAt.IsZero() {
		t.Error("CreatedAt is zero")
	}

	var normalSide string
	err = pool.QueryRow(context.Background(), `
		SELECT normal_side FROM ledger_accounts
		WHERE customer_account_id = $1 AND currency_code = $2 AND account_type = 'customer'
	`, created.ID, created.CurrencyCode).Scan(&normalSide)
	if err != nil {
		t.Fatalf("find ledger account: %v", err)
	}
	if normalSide != "credit" {
		t.Errorf("normal_side = %q, want credit", normalSide)
	}
}

func TestOpenAccountRejectsUnknownCustomer(t *testing.T) {
	pool := testPool(t)

	_, err := newService(pool).OpenAccount(context.Background(), 1<<62, "TJS")
	if !errors.Is(err, model.ErrCustomerNotFound) {
		t.Fatalf("OpenAccount() error = %v, want ErrCustomerNotFound", err)
	}
}

func TestOpenAccountRejectsInactiveCustomer(t *testing.T) {
	pool := testPool(t)
	customerID := createCustomer(t, pool, "blocked")

	_, err := newService(pool).OpenAccount(context.Background(), customerID, "TJS")
	if !errors.Is(err, model.ErrCustomerInactive) {
		t.Fatalf("OpenAccount() error = %v, want ErrCustomerInactive", err)
	}

	assertNoAccounts(t, pool, customerID)
}

func TestOpenAccountRejectsInactiveCurrency(t *testing.T) {
	pool := testPool(t)
	customerID := createCustomer(t, pool, "active")

	tag, err := pool.Exec(context.Background(),
		`UPDATE currencies SET is_active = false WHERE code = 'TJS'`)
	if err != nil {
		t.Fatalf("deactivate test currency: %v", err)
	}
	if tag.RowsAffected() != 1 {
		t.Fatal("expected seeded TJS currency to exist")
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(),
			`UPDATE currencies SET is_active = true WHERE code = 'TJS'`); err != nil {
			t.Errorf("restore test currency: %v", err)
		}
	})

	_, err = newService(pool).OpenAccount(context.Background(), customerID, "TJS")
	if !errors.Is(err, model.ErrCurrencyInactive) {
		t.Fatalf("OpenAccount() error = %v, want ErrCurrencyInactive", err)
	}

	assertNoAccounts(t, pool, customerID)
}

func TestOpenAccountRejectsUnknownCurrency(t *testing.T) {
	pool := testPool(t)
	customerID := createCustomer(t, pool, "active")

	_, err := newService(pool).OpenAccount(context.Background(), customerID, "XXX")
	if !errors.Is(err, model.ErrCurrencyNotFound) {
		t.Fatalf("OpenAccount() error = %v, want ErrCurrencyNotFound", err)
	}
}

func TestOpenAccountRollsBackWhenLedgerInsertFails(t *testing.T) {
	pool := testPool(t)
	customerID := createCustomer(t, pool, "active")

	_, err := pool.Exec(context.Background(), `
		CREATE OR REPLACE FUNCTION bankcore_test_reject_ledger_insert()
		RETURNS trigger
		LANGUAGE plpgsql
		AS $$
		BEGIN
			RAISE EXCEPTION 'intentional failure for service test';
		END;
		$$
	`)
	if err != nil {
		t.Fatalf("create test trigger function: %v", err)
	}
	_, err = pool.Exec(context.Background(), `
		CREATE TRIGGER bankcore_test_reject_ledger_insert
		BEFORE INSERT ON ledger_accounts
		FOR EACH ROW EXECUTE FUNCTION bankcore_test_reject_ledger_insert()
	`)
	if err != nil {
		t.Fatalf("create test trigger: %v", err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(),
			`DROP TRIGGER IF EXISTS bankcore_test_reject_ledger_insert ON ledger_accounts`); err != nil {
			t.Errorf("remove test trigger: %v", err)
		}
		if _, err := pool.Exec(context.Background(),
			`DROP FUNCTION IF EXISTS bankcore_test_reject_ledger_insert()`); err != nil {
			t.Errorf("remove test trigger function: %v", err)
		}
	})

	_, err = newService(pool).OpenAccount(context.Background(), customerID, "TJS")
	if err == nil {
		t.Fatal("OpenAccount() error = nil, want ledger insert error")
	}

	assertNoAccounts(t, pool, customerID)
}

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	databaseURL := os.Getenv("BANKCORE_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set BANKCORE_TEST_DATABASE_URL to a migrated, disposable database ending in _test")
	}

	parsedURL, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatalf("parse BANKCORE_TEST_DATABASE_URL: %v", err)
	}
	databaseName := strings.TrimPrefix(parsedURL.Path, "/")
	if !strings.HasSuffix(databaseName, "_test") {
		t.Fatalf("refusing to run integration tests against database %q; database name must end in _test", databaseName)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("create test database pool: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Fatalf("ping test database: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func createCustomer(t *testing.T, pool *pgxpool.Pool, status string) int64 {
	t.Helper()

	randomNumber, err := rand.Int(rand.Reader, big.NewInt(1_000_000_000))
	if err != nil {
		t.Fatalf("generate test INN: %v", err)
	}
	inn := fmt.Sprintf("%09d", randomNumber.Int64())

	var customerID int64
	err = pool.QueryRow(context.Background(), `
		INSERT INTO customers (first_name, last_name, inn, status)
		VALUES ('Test', 'Customer', $1, $2)
		RETURNING id
	`, inn, status).Scan(&customerID)
	if err != nil {
		t.Fatalf("insert test customer: %v", err)
	}

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		_, err := pool.Exec(ctx, `
			DELETE FROM ledger_accounts
			WHERE customer_account_id IN (
				SELECT id FROM accounts WHERE customer_id = $1
			)
		`, customerID)
		if err != nil {
			t.Errorf("delete test ledger accounts: %v", err)
		}
		if _, err := pool.Exec(ctx,
			`DELETE FROM accounts WHERE customer_id = $1`, customerID); err != nil {
			t.Errorf("delete test accounts: %v", err)
		}
		if _, err := pool.Exec(ctx,
			`DELETE FROM customers WHERE id = $1`, customerID); err != nil {
			t.Errorf("delete test customer: %v", err)
		}
	})

	return customerID
}

func assertNoAccounts(t *testing.T, pool *pgxpool.Pool, customerID int64) {
	t.Helper()

	var count int
	err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM accounts WHERE customer_id = $1`, customerID,
	).Scan(&count)
	if err != nil {
		t.Fatalf("count accounts: %v", err)
	}
	if count != 0 {
		t.Errorf("account count = %d, want 0", count)
	}
}
