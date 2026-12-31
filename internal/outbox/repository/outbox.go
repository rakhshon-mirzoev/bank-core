package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
	"github.com/rakhshon-mirzoev/bank-core/internal/outbox/model"
)

type OutboxRepository struct {
	pool *pgxpool.Pool
}

func NewOutboxRepository(pool *pgxpool.Pool) *OutboxRepository {
	return &OutboxRepository{pool: pool}
}

func (r *OutboxRepository) Add(ctx context.Context, eventType, key string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal %s event: %w", eventType, err)
	}
	_, err = postgres.Executor(ctx, r.pool).Exec(ctx, `
		INSERT INTO outbox (event_type, message_key, payload) VALUES ($1, $2, $3)
	`, eventType, key, body)
	if err != nil {
		return fmt.Errorf("add %s event to outbox: %w", eventType, err)
	}
	return nil
}

func (r *OutboxRepository) LockUnsent(ctx context.Context, limit int) ([]model.Message, error) {
	rows, err := postgres.Executor(ctx, r.pool).Query(ctx, `
		SELECT id, event_type, payload, attempts, message_key
		FROM outbox
		WHERE sent_at IS NULL AND failed_at IS NULL and next_attempt_at <= now()
		ORDER BY next_attempt_at, id
		LIMIT $1
		FOR UPDATE SKIP LOCKED
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("lock unsent messages: %w", err)
	}
	messages, err := pgx.CollectRows(rows, pgx.RowToStructByName[model.Message])
	if err != nil {
		return nil, fmt.Errorf("collect message rows: %w", err)
	}
	return messages, nil
}

func (r *OutboxRepository) MarkSent(ctx context.Context, ids []int64) error {
	_, err := postgres.Executor(ctx, r.pool).Exec(ctx, `
		UPDATE outbox SET sent_at = now() WHERE id = ANY($1)
	`, ids)
	if err != nil {
		return fmt.Errorf("set sent_at outbox messages: %w", err)
	}
	return nil
}

func (r *OutboxRepository) Retry(ctx context.Context, id int64, delay time.Duration) error {
	_, err := postgres.Executor(ctx, r.pool).Exec(ctx, `
		UPDATE outbox
		SET attempts = attempts + 1, next_attempt_at = now() + $2::interval
		WHERE id = $1
	`, id, delay)
	if err != nil {
		return fmt.Errorf("schedule message retry: %w", err)
	}
	return nil
}

func (r *OutboxRepository) GiveUp(ctx context.Context, id int64) error {
	_, err := postgres.Executor(ctx, r.pool).Exec(ctx, `
		UPDATE outbox
		SET attempts = attempts +1, failed_at = now()
		WHERE id = $1
	`, id)
	if err != nil {
		return fmt.Errorf("give up on message: %w", err)
	}
	return nil
}
