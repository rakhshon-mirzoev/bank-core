package service_test

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rakhshon-mirzoev/bank-core/internal/notifications/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/notifications/repository"
	"github.com/rakhshon-mirzoev/bank-core/internal/notifications/service"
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

func newCustomer(t *testing.T, pool *pgxpool.Pool) int64 {
	t.Helper()
	inn := fmt.Sprintf("%09d", time.Now().UnixNano()/1000%1_000_000_000)
	var id int64
	if err := pool.QueryRow(context.Background(),
		`INSERT INTO customers (first_name, last_name, inn) VALUES ('Test', 'Notify', $1) RETURNING id`, inn,
	).Scan(&id); err != nil {
		t.Fatalf("create customer: %v", err)
	}
	return id
}

func received(messageID, customerID int64) model.Event {
	return model.Event{
		MessageID: messageID,
		Type:      "transfer.received",
		Payload:   fmt.Appendf(nil, `{"operation_id":1,"customer_id":%d,"amount_minor":100,"currency_code":"TJS"}`, customerID),
	}
}

func count(t *testing.T, pool *pgxpool.Pool, customerID int64) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM notifications WHERE customer_id = $1 AND (data->>'amount_minor')::bigint = 100`, customerID,
	).Scan(&n); err != nil {
		t.Fatalf("count notifications: %v", err)
	}
	return n
}

// Одно письмо пришло десять раз сразу, второе один раз: уведомлений два.
func TestHandleIgnoresRepeats(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	vali := newCustomer(t, pool)
	svc := service.NewNotificationService(repository.NewNotificationRepository(pool))

	first, second := 1000+2*vali, 1001+2*vali

	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if err := svc.Handle(context.Background(), received(first, vali)); err != nil {
				t.Errorf("Handle() error = %v", err)
			}
		})
	}
	wg.Wait()
	if err := svc.Handle(context.Background(), received(second, vali)); err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	if n := count(t, pool, vali); n != 2 {
		t.Errorf("notifications = %d, want 2", n)
	}
}

func TestHandleBadAndUnknownEvents(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	svc := service.NewNotificationService(repository.NewNotificationRepository(pool))

	tests := []struct {
		name    string
		event   model.Event
		wantBad bool
	}{
		{"unknown type", model.Event{MessageID: 10, Type: "card.issued", Payload: []byte(`{}`)}, false},
		{"broken json", model.Event{MessageID: 11, Type: "transfer.received", Payload: []byte(`{`)}, true},
		{"no customer", model.Event{MessageID: 12, Type: "transfer.received", Payload: []byte(`{}`)}, true},
		{"no message id", received(0, 1), true},
		{"no such customer", received(13, 999999), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := svc.Handle(context.Background(), tt.event)
			if errors.Is(err, model.ErrBadEvent) != tt.wantBad || (!tt.wantBad && err != nil) {
				t.Errorf("Handle() error = %v, want bad event: %v", err, tt.wantBad)
			}
		})
	}
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM notifications WHERE message_id < 1000`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("notifications = %d, want 0", n)
	}
}

// База недоступна: письмо не виновато, его надо повторить.
func TestHandleDatabaseError(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	svc := service.NewNotificationService(repository.NewNotificationRepository(pool))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := svc.Handle(ctx, received(20, 1)); err == nil || errors.Is(err, model.ErrBadEvent) {
		t.Errorf("Handle() error = %v, want a retryable error", err)
	}
}

func TestListAndMarkRead(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.NewPool(t, env.AppDSN)
	svc := service.NewNotificationService(repository.NewNotificationRepository(pool))
	ali, vali := newCustomer(t, pool), newCustomer(t, pool)

	empty, err := svc.List(ctx, vali, nil, 2)
	if err != nil || empty.Items == nil || len(empty.Items) != 0 || empty.NextCursor != nil {
		t.Fatalf("empty List() = %+v, %v, want an empty page", empty, err)
	}

	base := time.Now().UnixNano()
	for i := range int64(3) {
		if err := svc.Handle(ctx, received(base+i, vali)); err != nil {
			t.Fatalf("Handle() error = %v", err)
		}
	}
	if err := svc.Handle(ctx, received(base+3, ali)); err != nil {
		t.Fatalf("Handle() error = %v", err)
	}

	first, err := svc.List(ctx, vali, nil, 2)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(first.Items) != 2 || first.NextCursor == nil || first.Items[0].MessageID != base+2 || first.Items[1].MessageID != base+1 {
		t.Fatalf("first page = %+v, want two newest and a cursor", first)
	}
	second, err := svc.List(ctx, vali, first.NextCursor, 2)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(second.Items) != 1 || second.NextCursor != nil || second.Items[0].MessageID != base {
		t.Fatalf("second page = %+v, want the oldest one without a cursor", second)
	}

	id := second.Items[0].ID
	readAt := func() *time.Time {
		t.Helper()
		page, err := svc.List(ctx, vali, nil, 3)
		if err != nil || len(page.Items) != 3 {
			t.Fatalf("List() = %+v, %v", page, err)
		}
		return page.Items[2].ReadAt
	}
	if err := svc.MarkRead(ctx, id, ali); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("foreign MarkRead() error = %v, want ErrNotFound", err)
	}
	if got := readAt(); got != nil {
		t.Errorf("read_at = %v after a foreign request, want nil", got)
	}
	if err := svc.MarkRead(ctx, id, vali); err != nil {
		t.Fatalf("MarkRead() error = %v", err)
	}
	was := readAt()
	if err := svc.MarkRead(ctx, id, vali); err != nil {
		t.Fatalf("repeated MarkRead() error = %v", err)
	}
	if now := readAt(); was == nil || now == nil || !now.Equal(*was) {
		t.Errorf("read_at changed from %v to %v", was, now)
	}
}
