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
