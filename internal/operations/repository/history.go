package repository

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
)

func (r *OperationRepository) AccountBelongsTo(ctx context.Context, accountID, customerID int64) (bool, error) {
	var ok bool
	err := postgres.Executor(ctx, r.pool).QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM accounts WHERE id = $1 AND customer_id = $2)
	`, accountID, customerID).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("check account owner: %w", err)
	}
	return ok, nil
}

func (r *OperationRepository) ListByAccount(ctx context.Context, accountID int64, cursor *int64, limit int) ([]model.HistoryItem, error) {
	rows, err := postgres.Executor(ctx, r.pool).Query(ctx, `
		SELECT fo.id, fo.operation_type AS type,
			   CASE WHEN fo.source_account_id = $1 THEN 'out' ELSE 'in' END AS direction,
			   CASE WHEN fo.source_account_id = $1 THEN fo.source_amount_minor ELSE fo.destination_amount_minor END AS amount_minor,
			   own.currency_code,
			   '****' || right(other.account_number, 4) AS counterparty,
			   fo.status,
			   fo.created_at
		FROM financial_operations fo
		JOIN accounts own ON own.id = $1
		LEFT JOIN accounts other ON other.id =
			CASE WHEN fo.source_account_id = $1
				THEN fo.destination_account_id
				ELSE fo.source_account_id
			END
		WHERE (fo.source_account_id = $1 OR fo.destination_account_id = $1)
			AND ($2::bigint IS NULL OR fo.id < $2)
		ORDER BY fo.id DESC
		LIMIT $3
	`, accountID, cursor, limit)
	if err != nil {
		return nil, fmt.Errorf("list operations: %w", err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByName[model.HistoryItem])
	if err != nil {
		return nil, fmt.Errorf("collect operations: %w", err)
	}
	return items, nil
}
