package repository

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
)

type OutboxRepository struct {
	pool *pgxpool.Pool
}

func NewOutboxRepository(pool *pgxpool.Pool) *OutboxRepository {
	return &OutboxRepository{pool: pool}
}

func (r *OutboxRepository) Add(ctx context.Context, eventType string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal %s event: %w", eventType, err)
	}
	_, err = postgres.Executor(ctx, r.pool).Exec(ctx, `
		INSERT INTO outbox (event_type, payload) VALUES ($1, $2)
	`, eventType, body)
	if err != nil {
		return fmt.Errorf("add %s event to outbox: %w", eventType, err)
	}
	return nil
}
