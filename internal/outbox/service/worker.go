package service

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/rakhshon-mirzoev/bank-core/internal/outbox/model"
)

const (
	batchSize     = 100
	batchTimeout  = 10 * time.Second
	maxAttempts   = 12
	minRetryDelay = 10 * time.Second
	maxRetryDelay = time.Hour
)

type Repository interface {
	LockUnsent(ctx context.Context, limit int) ([]model.Message, error)
	MarkSent(ctx context.Context, ids []int64) error
	Retry(ctx context.Context, id int64, delay time.Duration) error
	GiveUp(ctx context.Context, id int64) error
}

type Sender interface {
	Send(ctx context.Context, m model.Message) error
}

type TxManager interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}

type Worker struct {
	r        Repository
	sender   Sender
	tx       TxManager
	interval time.Duration
	logger   *slog.Logger
}

func NewWorker(r Repository, sender Sender, tx TxManager, interval time.Duration, logger *slog.Logger) *Worker {
	return &Worker{r: r, sender: sender, tx: tx, interval: interval, logger: logger}
}

func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := w.sendBatch(ctx); err != nil {
				w.logger.ErrorContext(ctx, "send outbox batch", "error", err)
			}
		}
	}
}

func (w *Worker) sendBatch(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), batchTimeout)
	defer cancel()

	return w.tx.WithinTx(ctx, func(ctx context.Context) error {
		messages, err := w.r.LockUnsent(ctx, batchSize)
		if err != nil {
			return err
		}

		sent := make([]int64, 0, len(messages))
		for _, m := range messages {
			err := w.sender.Send(ctx, m)
			if errors.Is(err, model.ErrUnavailable) {
				w.logger.WarnContext(ctx, "outbox destination is unavailable", "message_id", m.ID, "error", err)
				break
			}
			if err != nil {
				if err := w.handleFailure(ctx, m, err); err != nil {
					return err
				}
				continue
			}
			sent = append(sent, m.ID)
		}
		if len(sent) == 0 {
			return nil
		}
		return w.r.MarkSent(ctx, sent)
	})

}

func (w *Worker) handleFailure(ctx context.Context, m model.Message, sendErr error) error {
	attempt := m.Attempts + 1
	if attempt >= maxAttempts {
		w.logger.ErrorContext(ctx, "outbox message failed", "message_id", m.ID,
			"event_type", m.EventType, "attempt", attempt, "error", sendErr)
		return w.r.GiveUp(ctx, m.ID)
	}

	delay := retryDelay(m.Attempts)
	w.logger.WarnContext(ctx, "outbox message will be retried", "message_id", m.ID,
		"event_type", m.EventType, "attempt", attempt, "retry_in", delay.String(), "error", sendErr)
	return w.r.Retry(ctx, m.ID, delay)
}

func retryDelay(attempts int) time.Duration {
	delay := minRetryDelay
	for range attempts {
		delay *= 2
		if delay >= maxRetryDelay {
			return maxRetryDelay
		}
	}
	return delay
}
