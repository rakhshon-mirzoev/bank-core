package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
	"github.com/rakhshon-mirzoev/bank-core/internal/notifications/model"
)

type NotificationRepository struct {
	pool *pgxpool.Pool
}

func NewNotificationRepository(pool *pgxpool.Pool) *NotificationRepository {
	return &NotificationRepository{pool: pool}
}

func (r *NotificationRepository) Create(ctx context.Context, n model.Notification) error {
	_, err := postgres.Executor(ctx, r.pool).Exec(ctx, `
		INSERT INTO notifications (customer_id, message_id, type, data)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (message_id) DO NOTHING
	`, n.CustomerID, n.MessageID, n.Type, n.Data)
	if isBadData(err) {
		return fmt.Errorf("%w: message %d: %w", model.ErrBadEvent, n.MessageID, err)
	}
	if err != nil {
		return fmt.Errorf("create notification for message: %w", err)
	}
	return nil
}

func (r *NotificationRepository) List(ctx context.Context, customerID int64, cursor *int64, limit int) ([]model.Notification, error) {
	rows, err := postgres.Executor(ctx, r.pool).Query(ctx, `
		SELECT id, customer_id, message_id, type, data, created_at, read_at
		FROM notifications
		WHERE customer_id = $1 AND ($2::bigint IS NULL OR id < $2)
		ORDER BY id DESC
		LIMIT $3
	`, customerID, cursor, limit)
	if err != nil {
		return nil, fmt.Errorf("get notifications by customer id: %w", err)
	}
	notifications, err := pgx.CollectRows(rows, pgx.RowToStructByName[model.Notification])
	if err != nil {
		return nil, fmt.Errorf("collect notification rows: %w", err)
	}
	return notifications, nil
}

func (r *NotificationRepository) MarkRead(ctx context.Context, id, customerID int64) error {
	tg, err := postgres.Executor(ctx, r.pool).Exec(ctx, `
		UPDATE notifications SET read_at = COALESCE(read_at, now()) WHERE id = $1 AND customer_id = $2
	`, id, customerID)
	if err != nil {
		return fmt.Errorf("mark read notification: %w", err)
	}
	if tg.RowsAffected() == 0 {
		return model.ErrNotFound
	}
	return nil
}

func isBadData(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (strings.HasPrefix(pgErr.Code, "22") || strings.HasPrefix(pgErr.Code, "23"))
}
