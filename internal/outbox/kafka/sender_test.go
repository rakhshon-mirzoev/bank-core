package kafka

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/rakhshon-mirzoev/bank-core/internal/outbox/model"
)

const topic = "transfers"

func newCluster(t *testing.T) *kfake.Cluster {
	t.Helper()
	cluster, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(3, topic))
	if err != nil {
		t.Fatalf("start fake kafka: %v", err)
	}
	t.Cleanup(cluster.Close)
	return cluster
}

func newTestSender(t *testing.T, brokers []string, topic string) *Sender {
	t.Helper()
	s, err := NewSender(brokers, topic)
	if err != nil {
		t.Fatalf("NewSender() error = %v", err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestSend(t *testing.T) {
	cluster := newCluster(t)
	s := newTestSender(t, cluster.ListenAddrs(), topic)

	for id := int64(1); id <= 3; id++ {
		m := model.Message{ID: id, EventType: "transfer.received", MessageKey: "7", Payload: []byte(`{"amount_minor":100}`)}
		if err := s.Send(context.Background(), m); err != nil {
			t.Fatalf("Send() error = %v", err)
		}
	}

	consumer, err := kgo.NewClient(kgo.SeedBrokers(cluster.ListenAddrs()...), kgo.ConsumeTopics(topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
	if err != nil {
		t.Fatal(err)
	}
	defer consumer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var records []*kgo.Record
	for len(records) < 3 {
		fetches := consumer.PollFetches(ctx)
		if err := fetches.Err(); err != nil {
			t.Fatalf("read messages: %v", err)
		}
		records = append(records, fetches.Records()...)
	}
	for i, r := range records {
		if r.Partition != records[0].Partition {
			t.Error("messages with the same key must be in one partition")
		}
		headers := map[string]string{}
		for _, h := range r.Headers {
			headers[h.Key] = string(h.Value)
		}
		if want := string(rune('1' + i)); headers["message_id"] != want || headers["event_type"] != "transfer.received" {
			t.Errorf("headers = %v, want message_id %s", headers, want)
		}
		if string(r.Key) != "7" || string(r.Value) != `{"amount_minor":100}` {
			t.Errorf("record = %s %s", r.Key, r.Value)
		}
	}
}

func TestSendErrors(t *testing.T) {
	cluster := newCluster(t)
	addrs := cluster.ListenAddrs()
	big := []byte(`"` + strings.Repeat("a", 2<<20) + `"`)

	tests := []struct {
		name            string
		brokers         []string
		topic           string
		payload         []byte
		wantUnavailable bool
	}{
		{"kafka is down", []string{"127.0.0.1:1"}, topic, []byte(`{}`), true},
		{"no such topic", addrs, "typo", []byte(`{}`), true},
		{"message is too large", addrs, topic, big, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			start := time.Now()
			err := newTestSender(t, tt.brokers, tt.topic).Send(context.Background(), model.Message{ID: 1, Payload: tt.payload})
			if err == nil {
				t.Fatal("Send() must fail")
			}
			if got := errors.Is(err, model.ErrUnavailable); got != tt.wantUnavailable {
				t.Errorf("unavailable = %v, want %v, error: %v", got, tt.wantUnavailable, err)
			}
			if took := time.Since(start); took > sendTimeout+2*time.Second {
				t.Errorf("Send() took %v", took)
			}
		})
	}
}
