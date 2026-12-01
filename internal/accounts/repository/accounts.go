package repository

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rakhshon-mirzoev/bank-core/internal/accounts/model"
)

type AccountRepository struct {
	pool *pgxpool.Pool
}

func NewAccountRepository(pool *pgxpool.Pool) *AccountRepository {
	return &AccountRepository{pool: pool}
}

func (r *AccountRepository) Create(ctx context.Context, acc model.Account) (model.Account, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return model.Account{}, fmt.Errorf("begin account creation: %w", err)
	}
	defer tx.Rollback(ctx)

	var customerStatus string
	err = tx.QueryRow(ctx, `SELECT status FROM customers WHERE id = $1 FOR SHARE`, acc.CustomerID).Scan(&customerStatus)
	if err != nil {
		return model.Account{}, fmt.Errorf("find customer: %w", err)
	}
	if customerStatus != "active" {
		return model.Account{}, fmt.Errorf("customer is not active")
	}

	var currencyActive bool
	err = tx.QueryRow(ctx, `SELECT is_active FROM currencies WHERE code = $1 FOR SHARE`, acc.CurrencyCode).Scan(&currencyActive)
	if err != nil {
		return model.Account{}, fmt.Errorf("find currency: %w", err)
	}
	if !currencyActive {
		return model.Account{}, fmt.Errorf("currency is inactive")
	}

	err = tx.QueryRow(ctx, `INSERT INTO accounts (customer_id, account_number, currency_code) VALUES ($1, $2, $3) 
	RETURNING id, status, balance_minor_units, created_at`,
		acc.CustomerID,
		acc.AccountNumber,
		acc.CurrencyCode,
	).Scan(
		&acc.ID,
		&acc.Status,
		&acc.BalanceMinorUnits,
		&acc.CreatedAt,
	)
	if err != nil {
		return model.Account{}, fmt.Errorf("insert account: %w", err)
	}

	ledgerCode := fmt.Sprintf("customer:%d", acc.ID)
	ledgerName := "Customer account " + acc.AccountNumber

	_, err = tx.Exec(ctx, `
        INSERT INTO ledger_accounts
            (code, name, account_type, currency_code, customer_account_id)
        VALUES ($1, $2, 'customer', $3, $4)
    `,
		ledgerCode,
		ledgerName,
		acc.CurrencyCode,
		acc.ID,
	)
	if err != nil {
		return model.Account{}, fmt.Errorf("insert ledger account: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return model.Account{}, fmt.Errorf("commit account creation: %w", err)
	}

	return acc, nil
}
