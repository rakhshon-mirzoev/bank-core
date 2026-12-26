package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
	"github.com/rakhshon-mirzoev/bank-core/internal/ledger/model"
)

const (
	pgUniqueViolation            = "23505"
	balanceNonNegativeConstraint = "accounts_balance_minor_units_check"
)

type LedgerRepository struct {
	pool *pgxpool.Pool
}

func NewLedgerRepository(pool *pgxpool.Pool) *LedgerRepository {
	return &LedgerRepository{pool: pool}
}

func (r *LedgerRepository) GetAccounts(ctx context.Context, ids []int64) (map[int64]model.Account, error) {
	rows, err := postgres.Executor(ctx, r.pool).Query(ctx, `
		SELECT id, currency_code, normal_side, customer_account_id
		FROM ledger_accounts
		WHERE id = ANY($1)
	`, ids)
	if err != nil {
		return nil, fmt.Errorf("get ledger accounts: %w", err)
	}

	accounts, err := pgx.CollectRows(rows, pgx.RowToStructByPos[model.Account])
	if err != nil {
		return nil, fmt.Errorf("collect ledger accounts: %w", err)
	}

	result := make(map[int64]model.Account, len(accounts))
	for _, acc := range accounts {
		result[acc.ID] = acc
	}
	return result, nil
}

func (r *LedgerRepository) SystemAccountID(ctx context.Context, t model.AccountType, currency string) (int64, error) {
	var id int64

	if err := postgres.Executor(ctx, r.pool).
		QueryRow(ctx, `SELECT id FROM ledger_accounts WHERE account_type = $1 AND currency_code = $2 AND customer_account_id IS NULL`,
			t, currency).Scan(&id); errors.Is(err, pgx.ErrNoRows) {
		return 0, model.ErrAccountNotFound
	} else if err != nil {
		return 0, fmt.Errorf("get system account: %w", err)
	}

	return id, nil
}

func (r *LedgerRepository) CustomerAccountID(ctx context.Context, accountID int64) (int64, error) {
	var id int64
	err := postgres.Executor(ctx, r.pool).QueryRow(ctx,
		`SELECT id FROM ledger_accounts WHERE customer_account_id = $1`,
		accountID,
	).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, model.ErrAccountNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("get customer ledger account: %w", err)
	}
	return id, nil
}

func (r *LedgerRepository) CreateTransaction(ctx context.Context, operationID int64) (int64, error) {
	var id int64
	err := postgres.Executor(ctx, r.pool).QueryRow(ctx,
		`INSERT INTO ledger_transactions (financial_operation_id) VALUES ($1) RETURNING id`,
		operationID,
	).Scan(&id)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation {
		return 0, model.ErrAlreadyPosted
	}
	if err != nil {
		return 0, fmt.Errorf("insert ledger transaction: %w", err)
	}
	return id, nil
}

func (r *LedgerRepository) InsertEntry(ctx context.Context, txID int64, e model.Entry) error {
	_, err := postgres.Executor(ctx, r.pool).Exec(ctx, `
		INSERT INTO ledger_entries (ledger_transaction_id, ledger_account_id, side, amount_minor)
		VALUES ($1, $2, $3, $4)`,
		txID, e.LedgerAccountID, e.Side, e.AmountMinor,
	)
	if err != nil {
		return fmt.Errorf("insert ledger entry: %w", err)
	}
	return nil
}

func (r *LedgerRepository) ApplyBalance(ctx context.Context, accountID, delta int64) error {
	tag, err := postgres.Executor(ctx, r.pool).Exec(ctx,
		`UPDATE accounts SET balance_minor_units = balance_minor_units + $1 WHERE id = $2`,
		delta, accountID,
	)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName == balanceNonNegativeConstraint {
		return model.ErrInsufficientFunds
	}
	if err != nil {
		return fmt.Errorf("apply balance: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return model.ErrAccountNotFound
	}
	return nil
}
