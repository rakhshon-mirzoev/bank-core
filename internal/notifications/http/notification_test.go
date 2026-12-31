package notificationhttp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rakhshon-mirzoev/bank-core/internal/auth"
	"github.com/rakhshon-mirzoev/bank-core/internal/notifications/model"
)

type fakeService struct {
	err        error
	customerID int64
	id         int64
	limit      int
	cursor     *int64
}

func (f *fakeService) List(_ context.Context, customerID int64, cursor *int64, limit int) (model.Page, error) {
	f.customerID, f.cursor, f.limit = customerID, cursor, limit
	return model.Page{Items: []model.Notification{{ID: 1, CustomerID: 7, MessageID: 55, Type: "t", Data: []byte(`{}`)}}}, f.err
}

func (f *fakeService) MarkRead(_ context.Context, id, customerID int64) error {
	f.id, f.customerID = id, customerID
	return f.err
}

func do(svc *fakeService, method, path string, customerID *int64) *httptest.ResponseRecorder {
	h := NewNotificationHandler(svc, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /notifications", h.List)
	mux.HandleFunc("POST /notifications/{id}/read", h.MarkRead)

	r := httptest.NewRequest(method, path, nil)
	r = r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{UserID: 1, CustomerID: customerID}))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)
	return rec
}

func TestStatuses(t *testing.T) {
	customer := int64(7)
	tests := []struct {
		name     string
		method   string
		path     string
		customer *int64
		err      error
		want     int
	}{
		{"list", http.MethodGet, "/notifications", &customer, nil, http.StatusOK},
		{"list without customer", http.MethodGet, "/notifications", nil, nil, http.StatusForbidden},
		{"list bad limit", http.MethodGet, "/notifications?limit=101", &customer, nil, http.StatusBadRequest},
		{"list bad cursor", http.MethodGet, "/notifications?cursor=abc", &customer, nil, http.StatusBadRequest},
		{"list error", http.MethodGet, "/notifications", &customer, errors.New("db down"), http.StatusInternalServerError},
		{"read", http.MethodPost, "/notifications/2/read", &customer, nil, http.StatusNoContent},
		{"read without customer", http.MethodPost, "/notifications/2/read", nil, nil, http.StatusForbidden},
		{"read bad id", http.MethodPost, "/notifications/abc/read", &customer, nil, http.StatusBadRequest},
		{"read not found", http.MethodPost, "/notifications/2/read", &customer, fmt.Errorf("x: %w", model.ErrNotFound), http.StatusNotFound},
		{"read error", http.MethodPost, "/notifications/2/read", &customer, errors.New("db down"), http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if rec := do(&fakeService{err: tt.err}, tt.method, tt.path, tt.customer); rec.Code != tt.want {
				t.Fatalf("status = %d, want %d, body %s", rec.Code, tt.want, rec.Body)
			}
		})
	}
}

func TestPassesParams(t *testing.T) {
	customer := int64(7)
	svc := &fakeService{}
	rec := do(svc, http.MethodGet, "/notifications?limit=5&cursor=8", &customer)
	if svc.customerID != 7 || svc.limit != 5 || svc.cursor == nil || *svc.cursor != 8 {
		t.Errorf("unexpected list params: %+v", svc)
	}
	// Служебный номер письма клиенту не показываем.
	if body := rec.Body.String(); strings.Contains(body, "55") || !strings.Contains(body, `"read_at":null`) {
		t.Errorf("unexpected body: %s", body)
	}

	do(svc, http.MethodPost, "/notifications/2/read", &customer)
	if svc.id != 2 || svc.customerID != 7 {
		t.Errorf("unexpected read params: %+v", svc)
	}
}
