package repository_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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
)

func TestAccountCreate(t *testing.T) {
	pool := testPool(t)
	customerID := createCustomer(t, pool, "active")
	accountNumber := "TEST-" + randomID(t)

	repo := repository.NewAccountRepository(pool)
	created, err := repo.Create(context.Background(), model.Account{
		CustomerID:    customerID,
		AccountNumber: accountNumber,
		CurrencyCode:  "TJS",
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if created.ID == 0 {
		t.Fatal("Create() returned account with zero ID")
	}
	if created.CustomerID != customerID {
		t.Errorf("CustomerID = %d, want %d", created.CustomerID, customerID)
	}
	if created.AccountNumber != accountNumber {
		t.Errorf("AccountNumber = %q, want %q", created.AccountNumber, accountNumber)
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

	var ledgerAccountCount int
	err = pool.QueryRow(context.Background(), `
		SELECT count(*)
		FROM ledger_accounts
		WHERE customer_account_id = $1 AND currency_code = $2
	`, created.ID, created.CurrencyCode).Scan(&ledgerAccountCount)
	if err != nil {
		t.Fatalf("count ledger accounts: %v", err)
	}
	if ledgerAccountCount != 1 {
		t.Errorf("ledger account count = %d, want 1", ledgerAccountCount)
	}
}

func TestAccountCreateRejectsInactiveCustomer(t *testing.T) {
	pool := testPool(t)
	customerID := createCustomer(t, pool, "blocked")
	accountNumber := "TEST-" + randomID(t)

	repo := repository.NewAccountRepository(pool)
	_, err := repo.Create(context.Background(), model.Account{
		CustomerID:    customerID,
		AccountNumber: accountNumber,
		CurrencyCode:  "TJS",
	})
	if err == nil {
		t.Fatal("Create() error = nil, want inactive customer error")
	}

	assertAccountNotCreated(t, pool, accountNumber)
}

func TestAccountCreateRejectsInactiveCurrency(t *testing.T) {
	pool := testPool(t)
	customerID := createCustomer(t, pool, "active")
	accountNumber := "TEST-" + randomID(t)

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

	repo := repository.NewAccountRepository(pool)
	_, err = repo.Create(context.Background(), model.Account{
		CustomerID:    customerID,
		AccountNumber: accountNumber,
		CurrencyCode:  "TJS",
	})
	if err == nil {
		t.Fatal("Create() error = nil, want inactive currency error")
	}

	assertAccountNotCreated(t, pool, accountNumber)
}

func TestAccountCreateRollsBackWhenLedgerInsertFails(t *testing.T) {
	pool := testPool(t)
	customerID := createCustomer(t, pool, "active")
	accountNumber := "TEST-" + randomID(t)

	_, err := pool.Exec(context.Background(), `
		CREATE OR REPLACE FUNCTION bankcore_test_reject_ledger_insert()
		RETURNS trigger
		LANGUAGE plpgsql
		AS $$
		BEGIN
			RAISE EXCEPTION 'intentional failure for repository test';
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

	repo := repository.NewAccountRepository(pool)
	_, err = repo.Create(context.Background(), model.Account{
		CustomerID:    customerID,
		AccountNumber: accountNumber,
		CurrencyCode:  "TJS",
	})
	if err == nil {
		t.Fatal("Create() error = nil, want ledger insert error")
	}

	assertAccountNotCreated(t, pool, accountNumber)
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

func assertAccountNotCreated(t *testing.T, pool *pgxpool.Pool, accountNumber string) {
	t.Helper()

	var count int
	err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM accounts WHERE account_number = $1`,
		accountNumber,
	).Scan(&count)
	if err != nil {
		t.Fatalf("count accounts: %v", err)
	}
	if count != 0 {
		t.Errorf("account count = %d, want 0", count)
	}
}

func randomID(t *testing.T) string {
	t.Helper()

	var bytes [8]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		t.Fatalf("generate test identifier: %v", err)
	}
	return hex.EncodeToString(bytes[:])
}
