package service_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
	"github.com/rakhshon-mirzoev/bank-core/internal/outbox/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/outbox/repository"
	"github.com/rakhshon-mirzoev/bank-core/internal/outbox/service"
	"github.com/rakhshon-mirzoev/bank-core/internal/testutil/pgtest"
)

var env *pgtest.Env

func TestMain(m *testing.M) {
	startCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	var err error
	env, err = pgtest.Start(startCtx)
	cancel()
	if err != nil {
		log.Fatalf("start test postgres: %v", err)
	}

	code := m.Run()

	if err := env.Close(context.Background()); err != nil {
		log.Printf("close test postgres: %v", err)
	}
	os.Exit(code)
}

// fakeSender запоминает отправленное и не может отправить письма типа "broken".
// Пока down включён, на письме типа "closed" получатель недоступен.
type fakeSender struct {
	mu    sync.Mutex
	count map[int64]int
	down  atomic.Bool
}

func (s *fakeSender) Send(_ context.Context, m model.Message) error {
	if m.EventType == "broken" {
		return errors.New("cannot send")
	}
	if m.EventType == "closed" && s.down.Load() {
		return fmt.Errorf("%w: test", model.ErrUnavailable)
	}
	time.Sleep(time.Millisecond)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.count[m.ID]++
	return nil
}

func (s *fakeSender) total() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.count)
}

func startWorker(t *testing.T, pool *pgxpool.Pool, sender service.Sender) (stop func()) {
	t.Helper()
	w := service.NewWorker(repository.NewOutboxRepository(pool), sender, postgres.NewTxManager(pool),
		5*time.Millisecond, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.Run(ctx)
	}()
	stop = func() {
		cancel()
		<-done
	}
	t.Cleanup(stop)
	return stop
}

func addMessages(t *testing.T, pool *pgxpool.Pool, eventType, key string, n int) {
	t.Helper()
	repo := repository.NewOutboxRepository(pool)
	for i := range n {
		if err := repo.Add(context.Background(), eventType, key, map[string]int{"n": i}); err != nil {
			t.Fatalf("Add() error = %v", err)
		}
	}
}

func waitSent(t *testing.T, sender *fakeSender, want int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for sender.total() < want {
		if time.Now().After(deadline) {
			t.Fatalf("sent = %d, want %d", sender.total(), want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func unsent(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox WHERE sent_at IS NULL`).Scan(&n); err != nil {
		t.Fatalf("count unsent: %v", err)
	}
	return n
}

func TestTwoWorkersSendEachMessageOnce(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	addMessages(t, pool, "test", "test", 300)
	sender := &fakeSender{count: map[int64]int{}}

	stopFirst, stopSecond := startWorker(t, pool, sender), startWorker(t, pool, sender)
	waitSent(t, sender, 300)
	stopFirst()
	stopSecond()

	for id, n := range sender.count {
		if n != 1 {
			t.Errorf("message %d sent %d times, want 1", id, n)
		}
	}
	if n := unsent(t, pool); n != 0 {
		t.Errorf("unsent = %d, want 0", n)
	}
}

func TestBrokenMessagesDoNotBlockOthers(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	addMessages(t, pool, "broken", "key", 100)
	addMessages(t, pool, "test", "key", 1)
	sender := &fakeSender{count: map[int64]int{}}

	stop := startWorker(t, pool, sender)
	waitSent(t, sender, 1)
	stop()

	// Каждое сломанное пробовали один раз, следующая попытка через 10 секунд.
	var postponed int
	if err := pool.QueryRow(context.Background(), `
		SELECT count(*) FROM outbox
		WHERE event_type = 'broken' AND sent_at IS NULL AND failed_at IS NULL AND attempts = 1
			AND next_attempt_at BETWEEN now() + interval '1 second' AND now() + interval '10 seconds'`,
	).Scan(&postponed); err != nil {
		t.Fatalf("count postponed: %v", err)
	}
	if postponed != 100 {
		t.Errorf("postponed = %d, want 100", postponed)
	}
	clearOutbox(t, pool)
}

// Получатель пропал посреди пачки: ушедшее отмечено, остальные ждут и попытки не тратят.
func TestUnavailableDoesNotSpendAttempts(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	addMessages(t, pool, "test", "key", 2)
	addMessages(t, pool, "closed", "key", 1)
	addMessages(t, pool, "test", "key", 1)
	sender := &fakeSender{count: map[int64]int{}}
	sender.down.Store(true)

	stop := startWorker(t, pool, sender)
	waitSent(t, sender, 2)
	time.Sleep(100 * time.Millisecond) // за это время курьер зайдёт ещё много раз
	stop()

	var waiting int
	if err := pool.QueryRow(context.Background(), `
		SELECT count(*) FROM outbox
		WHERE sent_at IS NULL AND failed_at IS NULL AND attempts = 0 AND next_attempt_at <= now()`,
	).Scan(&waiting); err != nil {
		t.Fatalf("count waiting: %v", err)
	}
	if waiting != 2 || sender.total() != 2 {
		t.Errorf("waiting = %d, sent = %d, want 2 and 2", waiting, sender.total())
	}

	sender.down.Store(false)
	stop = startWorker(t, pool, sender)
	waitSent(t, sender, 4)
	stop()
	for id, n := range sender.count {
		if n != 1 {
			t.Errorf("message %d sent %d times, want 1", id, n)
		}
	}
	if n := unsent(t, pool); n != 0 {
		t.Errorf("unsent = %d, want 0", n)
	}
}

func TestWorkerGivesUp(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	addMessages(t, pool, "broken", "key", 1)
	// Позади 11 неудачных попыток, эта последняя.
	if _, err := pool.Exec(context.Background(), `UPDATE outbox SET attempts = 11 WHERE event_type = 'broken'`); err != nil {
		t.Fatal(err)
	}
	addMessages(t, pool, "test", "key", 1)
	sender := &fakeSender{count: map[int64]int{}}

	stop := startWorker(t, pool, sender)
	waitSent(t, sender, 1)
	stop()

	var attempts int
	var failed bool
	if err := pool.QueryRow(context.Background(),
		`SELECT attempts, failed_at IS NOT NULL FROM outbox WHERE event_type = 'broken'`,
	).Scan(&attempts, &failed); err != nil {
		t.Fatalf("read broken message: %v", err)
	}
	if attempts != 12 || !failed {
		t.Errorf("attempts = %d, failed = %v, want 12, true", attempts, failed)
	}
	clearOutbox(t, pool)
}

func clearOutbox(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `DELETE FROM outbox`); err != nil {
		t.Fatalf("clear outbox: %v", err)
	}
}
