package kafka

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/rakhshon-mirzoev/bank-core/internal/outbox/model"
)

const sendTimeout = 3 * time.Second

type Sender struct {
	client *kgo.Client
}

func NewSender(brokers []string, topic string) (*Sender, error) {
	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.DefaultProduceTopic(topic),
		kgo.RequiredAcks(kgo.AllISRAcks()),
		kgo.AllowIdempotentProduceCancellation(),
	)
	if err != nil {
		return nil, fmt.Errorf("create kafka client: %w", err)
	}
	return &Sender{client: client}, nil
}

func (s *Sender) Send(ctx context.Context, m model.Message) error {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()

	record := &kgo.Record{
		Key:   []byte(m.MessageKey),
		Value: m.Payload,
		Headers: []kgo.RecordHeader{
			{Key: "message_id", Value: []byte(strconv.FormatInt(m.ID, 10))},
			{Key: "event_type", Value: []byte(m.EventType)},
		},
	}
	err := s.client.ProduceSync(ctx, record).FirstErr()
	if err == nil {
		return nil
	}
	if isBadMessage(err) {
		return fmt.Errorf("kafka rejected message: %w", err)
	}
	return fmt.Errorf("%w, %w", model.ErrUnavailable, err)
}

func (s *Sender) Close() {
	s.client.Close()
}

func isBadMessage(err error) bool {
	return errors.Is(err, kerr.MessageTooLarge) || errors.Is(err, kerr.InvalidRecord)
}
