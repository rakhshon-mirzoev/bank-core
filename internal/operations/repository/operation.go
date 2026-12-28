package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
)

type OperationRepository struct {
	pool *pgxpool.Pool
}

func NewOperationRepository(pool *pgxpool.Pool) *OperationRepository {
	return &OperationRepository{pool: pool}
}

func (r *OperationRepository) LockAccount(ctx context.Context, accountID int64) (status, currency string, err error) {
	err = postgres.Executor(ctx, r.pool).QueryRow(ctx,
		`SELECT status, currency_code FROM accounts WHERE id = $1 FOR UPDATE`,
		accountID,
	).Scan(&status, &currency)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", model.ErrAccountNotFound
	}
	if err != nil {
		return "", "", fmt.Errorf("lock account: %w", err)
	}
	return status, currency, nil
}

func (r *OperationRepository) CreateDeposit(ctx context.Context, accountID, amountMinor int64) (model.Operation, error) {
	op := model.Operation{DestinationAccountID: accountID, AmountMinor: amountMinor}
	err := postgres.Executor(ctx, r.pool).QueryRow(ctx, `
		INSERT INTO financial_operations (
			operation_type, destination_account_id,
			source_amount_minor, destination_amount_minor,
			status, completed_at
		)
		VALUES ($1, $2, $3, $3, $4, now())
		RETURNING id, operation_type, status, created_at`,
		model.TypeDeposit, accountID, amountMinor, model.StatusCompleted,
	).Scan(&op.ID, &op.Type, &op.Status, &op.CreatedAt)
	if err != nil {
		return model.Operation{}, fmt.Errorf("insert deposit operation: %w", err)
	}
	return op, nil
}

func (r *OperationRepository) AccountIDByNumber(ctx context.Context, number string) (int64, error) {
	var id int64
	err := postgres.Executor(ctx, r.pool).QueryRow(ctx, `
	    SELECT id FROM accounts WHERE account_number = $1
	`, number).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, model.ErrRecipientNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("get account by number: %w", err)
	}

	return id, nil
}

func (r *OperationRepository) LockAccounts(ctx context.Context, ids ...int64) (map[int64]model.Account, error) {
	rows, err := postgres.Executor(ctx, r.pool).Query(ctx, `
		SELECT a.id, a.customer_id, a.status, a.currency_code, c.status AS customer_status
		FROM accounts a
		JOIN customers c ON c.id = a.customer_id
		WHERE a.id = ANY($1)
		ORDER BY a.id
		FOR UPDATE OF a
		FOR SHARE OF c
	`, ids)
	if err != nil {
		return nil, fmt.Errorf("lock accounts: %w", err)
	}
	accounts, err := pgx.CollectRows(rows, pgx.RowToStructByName[model.Account])
	if err != nil {
		return nil, fmt.Errorf("collect locked accounts: %w", err)
	}
	result := make(map[int64]model.Account, len(accounts))
	for _, acc := range accounts {
		result[acc.ID] = acc
	}
	return result, nil
}

func (r *OperationRepository) CreateTransfer(ctx context.Context, sourceID, destinationID, amountMinor int64) (model.Operation, error) {
	op := model.Operation{
		SourceAccountID:      &sourceID,
		DestinationAccountID: destinationID,
		AmountMinor:          amountMinor,
	}
	err := postgres.Executor(ctx, r.pool).QueryRow(ctx, `
		INSERT INTO financial_operations (
			operation_type, source_account_id, destination_account_id,
			source_amount_minor, destination_amount_minor,
			status, completed_at
		)
		VALUES ($1, $2, $3, $4, $4, $5, now())
		RETURNING id, operation_type, status, created_at`,
		model.TypeInternalTransfer, sourceID, destinationID, amountMinor, model.StatusCompleted,
	).Scan(&op.ID, &op.Type, &op.Status, &op.CreatedAt)
	if err != nil {
		return model.Operation{}, fmt.Errorf("insert transfer operation: %w", err)
	}
	return op, nil
}
