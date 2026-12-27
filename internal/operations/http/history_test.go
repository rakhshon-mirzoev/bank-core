package operationhttp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rakhshon-mirzoev/bank-core/internal/auth"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/service"
)

type fakeHistory struct {
	err error
	got service.HistoryInput
}

func (f *fakeHistory) History(_ context.Context, in service.HistoryInput) (model.HistoryPage, error) {
	f.got = in
	if f.err != nil {
		return model.HistoryPage{}, fmt.Errorf("history: %w", f.err)
	}
	return model.HistoryPage{Items: []model.HistoryItem{}}, nil
}

func getHistory(svc *fakeHistory, path string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /accounts/{id}/operations", NewHistoryHandler(svc, slog.New(slog.NewJSONHandler(io.Discard, nil))).List)

	customerID := int64(7)
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r = r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{UserID: 1, CustomerID: &customerID}))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)
	return rec
}

func TestListHistory(t *testing.T) {
	tests := []struct {
		name string
		path string
		err  error
		want int
	}{
		{"ok", "/accounts/42/operations", nil, http.StatusOK},
		{"bad id", "/accounts/abc/operations", nil, http.StatusBadRequest},
		{"zero limit", "/accounts/42/operations?limit=0", nil, http.StatusBadRequest},
		{"limit too big", "/accounts/42/operations?limit=101", nil, http.StatusBadRequest},
		{"bad cursor", "/accounts/42/operations?cursor=abc", nil, http.StatusBadRequest},
		{"not found", "/accounts/42/operations", model.ErrAccountNotFound, http.StatusNotFound},
		{"internal", "/accounts/42/operations", errors.New("db down"), http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if rec := getHistory(&fakeHistory{err: tt.err}, tt.path); rec.Code != tt.want {
				t.Fatalf("status = %d, want %d, body %s", rec.Code, tt.want, rec.Body)
			}
		})
	}
}

func TestListHistoryPassesParams(t *testing.T) {
	svc := &fakeHistory{}
	getHistory(svc, "/accounts/42/operations?limit=5&cursor=8")

	if svc.got.CustomerID != 7 || svc.got.AccountID != 42 || svc.got.Limit != 5 ||
		svc.got.Cursor == nil || *svc.got.Cursor != 8 {
		t.Errorf("unexpected input: %+v", svc.got)
	}
}
