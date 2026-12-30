package service

import (
	"context"
	"log/slog"

	"github.com/rakhshon-mirzoev/bank-core/internal/outbox/model"
)

type LogSender struct {
	logger *slog.Logger
}

func NewLogSender(logger *slog.Logger) *LogSender {
	return &LogSender{logger: logger}
}

func (s *LogSender) Send(ctx context.Context, m model.Message) error {
	s.logger.InfoContext(ctx, "outbox message sent", "message_id", m.ID, "event_type", m.EventType)
	return nil
}
