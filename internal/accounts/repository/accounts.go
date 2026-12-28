package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rakhshon-mirzoev/bank-core/internal/accounts/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
)

type AccountRepository struct {
	pool *pgxpool.Pool
}

func NewAccountRepository(pool *pgxpool.Pool) *AccountRepository {
	return &AccountRepository{pool: pool}
}

func (r *AccountRepository) LockCustomerStatus(ctx context.Context, customerID int64) (string, error) {
	var status string
	err := postgres.Executor(ctx, r.pool).QueryRow(ctx,
		`SELECT status FROM customers WHERE id = $1 FOR SHARE`,
		customerID,
	).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", model.ErrCustomerNotFound
	}
	if err != nil {
		return "", fmt.Errorf("lock customer status: %w", err)
	}
	return status, nil
}

func (r *AccountRepository) LockCurrencyActive(ctx context.Context, code string) (bool, error) {
	var active bool
	err := postgres.Executor(ctx, r.pool).QueryRow(ctx,
		`SELECT is_active FROM currencies WHERE code = $1 FOR SHARE`,
		code,
	).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, model.ErrCurrencyNotFound
	}
	if err != nil {
		return false, fmt.Errorf("lock currency: %w", err)
	}
	return active, nil
}

func (r *AccountRepository) Create(ctx context.Context, acc model.Account) (model.Account, error) {
	err := postgres.Executor(ctx, r.pool).QueryRow(ctx, `
		INSERT INTO accounts (customer_id, account_number, currency_code)
		VALUES ($1, $2, $3)
		RETURNING id, status, balance_minor_units, created_at`,
		acc.CustomerID, acc.AccountNumber, acc.CurrencyCode,
	).Scan(&acc.ID, &acc.Status, &acc.BalanceMinorUnits, &acc.CreatedAt)
	if err != nil {
		return model.Account{}, fmt.Errorf("insert account: %w", err)
	}
	return acc, nil
}

func (r *AccountRepository) CreateLedgerAccount(ctx context.Context, acc model.Account) error {
	_, err := postgres.Executor(ctx, r.pool).Exec(ctx, `
		INSERT INTO ledger_accounts (code, name, account_type, normal_side, currency_code, customer_account_id)
		VALUES ($1, $2, 'customer', 'credit', $3, $4)`,
		fmt.Sprintf("customer:%d", acc.ID),
		"Customer account "+acc.AccountNumber,
		acc.CurrencyCode,
		acc.ID,
	)
	if err != nil {
		return fmt.Errorf("insert ledger account: %w", err)
	}
	return nil
}

func (r *AccountRepository) ListByCustomer(ctx context.Context, customerID int64) ([]model.Account, error) {
	rows, err := postgres.Executor(ctx, r.pool).Query(ctx, `
		SELECT id, customer_id, account_number, currency_code, status, balance_minor_units, created_at
		FROM accounts
		WHERE customer_id = $1
		ORDER BY created_at DESC, id DESC`,
		customerID,
	)
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}
	accounts, err := pgx.CollectRows(rows, pgx.RowToStructByPos[model.Account])
	if err != nil {
		return nil, fmt.Errorf("scan accounts: %w", err)
	}
	return accounts, nil
}

func (r *AccountRepository) LockStatus(ctx context.Context, accountID int64) (string, error) {
	var status string
	err := postgres.Executor(ctx, r.pool).QueryRow(ctx, `
		SELECT status FROM accounts WHERE id = $1 FOR UPDATE
	`, accountID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", model.ErrAccountNotFound
	}
	if err != nil {
		return "", fmt.Errorf("lock account status: %w", err)
	}
	return status, nil
}

func (r *AccountRepository) UpdateStatus(ctx context.Context, accountID int64, status string) error {
	_, err := postgres.Executor(ctx, r.pool).Exec(ctx, `
		UPDATE accounts SET status = $1 WHERE id = $2
	`, status, accountID)
	if err != nil {
		return fmt.Errorf("update account status: %w", err)
	}
	return nil
}
