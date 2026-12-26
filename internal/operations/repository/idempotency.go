package repository

import (
	"context"
	"fmt"

	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
)

func (r *OperationRepository) ClaimKey(ctx context.Context, userID int64, key string) (bool, error) {
	tg, err := postgres.Executor(ctx, r.pool).Exec(ctx, `
		INSERT INTO idempotency_keys(user_id, key)
		VALUES($1, $2)
		ON CONFLICT (user_id, key) DO NOTHING
	`, userID, key)
	if err != nil {
		return false, fmt.Errorf("claim idempotency key: %w", err)
	}
	return tg.RowsAffected() == 1, nil
}

func (r *OperationRepository) LinkKey(ctx context.Context, userID int64, key string, operationID int64) error {
	_, err := postgres.Executor(ctx, r.pool).Exec(ctx, `
		UPDATE idempotency_keys SET operation_id = $1 WHERE user_id = $2 AND key = $3
	`, operationID, userID, key)
	if err != nil {
		return fmt.Errorf("link idempotency key: %w", err)
	}
	return nil
}

func (r *OperationRepository) OperationByKey(ctx context.Context, userID int64, key string) (model.Operation, error) {
	var op model.Operation
	err := postgres.Executor(ctx, r.pool).QueryRow(ctx, `
		SELECT fo.id, fo.operation_type, fo.source_account_id, fo.destination_account_id,
			   fo.source_amount_minor, a.currency_code, fo.status, fo.created_at
		FROM financial_operations fo
		JOIN idempotency_keys ik ON ik.operation_id = fo.id
		JOIN accounts a ON a.id = fo.destination_account_id
		WHERE ik.user_id = $1 AND ik.key = $2
	`, userID, key).Scan(&op.ID, &op.Type, &op.SourceAccountID, &op.DestinationAccountID,
		&op.AmountMinor, &op.CurrencyCode, &op.Status, &op.CreatedAt)
	if err != nil {
		return model.Operation{}, fmt.Errorf("find operation by idempotency key: %w", err)
	}
	return op, nil
}
