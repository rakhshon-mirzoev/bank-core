package kafka

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/rakhshon-mirzoev/bank-core/internal/notifications/model"
)

const (
	group         = "notifications"
	batchSize     = 100
	retryDelay    = 5 * time.Second
	commitTimeout = 3 * time.Second
)

type Handler interface {
	Handle(ctx context.Context, e model.Event) error
}

type Consumer struct {
	client     *kgo.Client
	handler    Handler
	retryDelay time.Duration
	logger     *slog.Logger
}

func NewConsumer(brokers []string, topic string, handler Handler, logger *slog.Logger) (*Consumer, error) {
	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.DisableAutoCommit(),
	)
	if err != nil {
		return nil, fmt.Errorf("create kafka consumer: %w", err)
	}
	return &Consumer{
		client:     client,
		handler:    handler,
		retryDelay: retryDelay,
		logger:     logger,
	}, nil
}

func (c *Consumer) Run(ctx context.Context) {
	for ctx.Err() == nil {
		fetches := c.client.PollRecords(ctx, batchSize)
		if ctx.Err() != nil {
			return
		}
		fetches.EachError(func(topic string, partition int32, err error) {
			c.logger.WarnContext(ctx, "read kafka", "topic", topic, "partition", partition, "error", err)
		})

		records := fetches.Records()
		done := 0

		for done < len(records) && c.process(ctx, records[done]) {
			done++
		}
		c.commit(ctx, records[:done])
	}
}

func (c *Consumer) Close() {
	c.client.Close()
}

func (c *Consumer) process(ctx context.Context, r *kgo.Record) bool {
	e := toEvent(r)
	for {
		err := c.handler.Handle(ctx, e)
		if err == nil {
			return true
		}
		if errors.Is(err, model.ErrBadEvent) {
			c.logger.ErrorContext(ctx, "notification event skipped", "message_id", e.MessageID,
				"partition", r.Partition, "offset", r.Offset, "error", err)
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		c.logger.WarnContext(ctx, "notification event will be retried", "message_id", e.MessageID, "error", err)
		select {
		case <-ctx.Done():
			return false
		case <-time.After(c.retryDelay):
		}
	}
}

func (c *Consumer) commit(ctx context.Context, records []*kgo.Record) {
	if len(records) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), commitTimeout)
	defer cancel()
	if err := c.client.CommitRecords(ctx, records...); err != nil {
		c.logger.WarnContext(ctx, "commit kafka offsets", "error", err)
	}
}

func toEvent(r *kgo.Record) model.Event {
	e := model.Event{Payload: r.Value}
	for _, h := range r.Headers {
		switch h.Key {
		case "message_id":
			e.MessageID, _ = strconv.ParseInt(string(h.Value), 10, 64)
		case "event_type":
			e.Type = string(h.Value)
		}
	}
	return e
}
