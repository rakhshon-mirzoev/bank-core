package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"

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

func isBadData(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (strings.HasPrefix(pgErr.Code, "22") || strings.HasPrefix(pgErr.Code, "23"))
}
