package kafka

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/rakhshon-mirzoev/bank-core/internal/notifications/model"
)

const topic = "transfers"

// fakeHandler помнит обработанные письма и ошибается так, как велит fail.
type fakeHandler struct {
	mu    sync.Mutex
	done  []int64
	calls int
	fail  func(e model.Event, call int) error
}

func (h *fakeHandler) Handle(_ context.Context, e model.Event) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls++
	if h.fail != nil {
		if err := h.fail(e, h.calls); err != nil {
			return err
		}
	}
	h.done = append(h.done, e.MessageID)
	return nil
}

func (h *fakeHandler) snapshot() (done []int64, calls int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.done), h.calls
}

// newBroker: одна тетрадь, чтобы порядок писем был известен.
func newBroker(t *testing.T) []string {
	t.Helper()
	cluster, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, topic))
	if err != nil {
		t.Fatalf("start fake kafka: %v", err)
	}
	t.Cleanup(cluster.Close)
	return cluster.ListenAddrs()
}

func produce(t *testing.T, brokers []string, ids ...int64) {
	t.Helper()
	client, err := kgo.NewClient(kgo.SeedBrokers(brokers...), kgo.DefaultProduceTopic(topic))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for _, id := range ids {
		r := &kgo.Record{Value: []byte(`{}`), Headers: []kgo.RecordHeader{
			{Key: "message_id", Value: []byte(strconv.FormatInt(id, 10))},
			{Key: "event_type", Value: []byte("test")},
		}}
		if err := client.ProduceSync(context.Background(), r).FirstErr(); err != nil {
			t.Fatalf("produce: %v", err)
		}
	}
}

func startConsumer(t *testing.T, brokers []string, h Handler) (stop func()) {
	t.Helper()
	c, err := NewConsumer(brokers, topic, h, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("NewConsumer() error = %v", err)
	}
	c.retryDelay = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		c.Run(ctx)
	}()
	stop = sync.OnceFunc(func() {
		cancel()
		<-finished
		c.Close()
	})
	t.Cleanup(stop)
	return stop
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout: %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func assertDone(t *testing.T, h *fakeHandler, want ...int64) {
	t.Helper()
	waitFor(t, "handle messages", func() bool { done, _ := h.snapshot(); return len(done) >= len(want) })
	if done, _ := h.snapshot(); !slices.Equal(done, want) {
		t.Errorf("handled = %v, want %v", done, want)
	}
}

// После перезапуска читаем с закладки, а не с начала.
func TestConsumerContinuesFromOffset(t *testing.T) {
	brokers := newBroker(t)
	produce(t, brokers, 1, 2)
	first := &fakeHandler{}
	stop := startConsumer(t, brokers, first)
	assertDone(t, first, 1, 2)
	stop()

	produce(t, brokers, 3)
	second := &fakeHandler{}
	startConsumer(t, brokers, second)
	assertDone(t, second, 3)
}

// Испорченное письмо не держит остальные, временная ошибка повторяется и письмо не теряет.
func TestConsumerErrors(t *testing.T) {
	brokers := newBroker(t)
	produce(t, brokers, 1, 2, 3)
	h := &fakeHandler{fail: func(e model.Event, call int) error {
		if e.MessageID == 1 {
			return model.ErrBadEvent
		}
		if e.MessageID == 2 && call < 5 {
			return errors.New("database is down")
		}
		return nil
	}}
	startConsumer(t, brokers, h)
	assertDone(t, h, 2, 3)
}

// Сервер остановили, пока база лежала: письмо придёт снова.
func TestConsumerStopKeepsUnhandled(t *testing.T) {
	brokers := newBroker(t)
	produce(t, brokers, 1, 2)
	broken := &fakeHandler{fail: func(e model.Event, _ int) error {
		if e.MessageID == 2 {
			return errors.New("database is down")
		}
		return nil
	}}
	stop := startConsumer(t, brokers, broken)
	waitFor(t, "retries", func() bool { _, calls := broken.snapshot(); return calls > 3 })
	stop()

	healthy := &fakeHandler{}
	startConsumer(t, brokers, healthy)
	assertDone(t, healthy, 2)
}

// Без Kafka сервер всё равно должен запускаться и быстро останавливаться.
func TestConsumerStopsWithoutKafka(t *testing.T) {
	stop := startConsumer(t, []string{"127.0.0.1:1"}, &fakeHandler{})
	time.Sleep(200 * time.Millisecond)
	start := time.Now()
	stop()
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("stop took %v", took)
	}
}
