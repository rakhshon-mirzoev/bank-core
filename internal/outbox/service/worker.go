package service

import (
	"context"
	"log/slog"
	"time"

	"github.com/rakhshon-mirzoev/bank-core/internal/outbox/model"
)

const (
	batchSize    = 100
	batchTimeout = 10 * time.Second
)

type Repository interface {
	LockUnsent(ctx context.Context, limit int) ([]model.Message, error)
	MarkSent(ctx context.Context, ids []int64) error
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
			if err := w.sender.Send(ctx, m); err != nil {
				w.logger.ErrorContext(ctx, "send outbox message", "message_id", m.ID,
					"event_type", m.EventType, "error", err)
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
