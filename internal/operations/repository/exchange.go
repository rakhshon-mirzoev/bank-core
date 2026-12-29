package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
)

func (r *OperationRepository) Rates(ctx context.Context, currency string) (model.Rates, error) {
	var rates model.Rates
	err := postgres.Executor(ctx, r.pool).QueryRow(ctx, `
		SELECT trim_scale(buy_rate)::text, trim_scale(sell_rate)::text
		FROM exchange_rates
		WHERE currency_code = $1
	`, currency).Scan(&rates.Buy, &rates.Sell)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Rates{}, model.ErrRateNotFound
	}
	if err != nil {
		return model.Rates{}, fmt.Errorf("get exchange rates: %w", err)
	}
	return rates, nil
}

func (r *OperationRepository) CreateExchange(ctx context.Context, ex model.Exchange) (model.Exchange, error) {
	err := postgres.Executor(ctx, r.pool).QueryRow(ctx, `
		INSERT INTO financial_operations(
			operation_type, source_account_id, destination_account_id,
			source_amount_minor, destination_amount_minor,
			exchange_rate_snapshot, status, completed_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, now())
		RETURNING id, status, created_at;
	`, model.TypeFXExchange, ex.SourceAccountID, ex.DestinationAccountID,
		ex.SourceAmountMinor, ex.DestinationAmountMinor, ex.Rate, model.StatusCompleted,
	).Scan(&ex.ID, &ex.Status, &ex.CreatedAt)
	if err != nil {
		return model.Exchange{}, fmt.Errorf("insert exchange operation: %w", err)
	}
	return ex, nil
}

func (r *OperationRepository) ExchangeByKey(ctx context.Context, userID int64, key string) (model.Exchange, error) {
	var ex model.Exchange
	err := postgres.Executor(ctx, r.pool).QueryRow(ctx, `
		SELECT fo.id, fo.source_account_id, fo.destination_account_id,
			   fo.source_amount_minor, fo.destination_amount_minor,
			   trim_scale(fo.exchange_rate_snapshot)::text, fo.status, fo.created_at
		FROM financial_operations fo
		JOIN idempotency_keys ik ON fo.id = ik.operation_id
		WHERE ik.user_id = $1 AND ik.key = $2 AND fo.operation_type = $3
	`, userID, key, model.TypeFXExchange).Scan(&ex.ID, &ex.SourceAccountID, &ex.DestinationAccountID,
		&ex.SourceAmountMinor, &ex.DestinationAmountMinor, &ex.Rate, &ex.Status, &ex.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Exchange{}, model.ErrIdempotencyKeyReused
	}
	if err != nil {
		return model.Exchange{}, fmt.Errorf("find exchange by idempotency key: %w", err)
	}
	return ex, nil
}
