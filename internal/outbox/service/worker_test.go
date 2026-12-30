package service_test

import (
	"context"
	"errors"
	"io"
	"log"
	"log/slog"
	"os"
	"sync"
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
type fakeSender struct {
	mu    sync.Mutex
	count map[int64]int
}

func (s *fakeSender) Send(_ context.Context, m model.Message) error {
	if m.EventType == "broken" {
		return errors.New("cannot send")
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

func addMessages(t *testing.T, pool *pgxpool.Pool, eventType string, n int) {
	t.Helper()
	repo := repository.NewOutboxRepository(pool)
	for i := range n {
		if err := repo.Add(context.Background(), eventType, map[string]int{"n": i}); err != nil {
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
	addMessages(t, pool, "test", 300)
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

func TestFailedMessageStaysUnsent(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	addMessages(t, pool, "broken", 1)
	addMessages(t, pool, "test", 1)
	sender := &fakeSender{count: map[int64]int{}}

	stop := startWorker(t, pool, sender)
	waitSent(t, sender, 1)
	stop()

	if n := unsent(t, pool); n != 1 {
		t.Errorf("unsent = %d, want 1: only the broken message must stay", n)
	}
}
