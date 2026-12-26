package operationhttp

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
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/service"
)

type fakeService struct {
	err    error
	called bool
}

func (f *fakeService) Deposit(_ context.Context, in service.DepositInput) (model.Operation, error) {
	f.called = true
	if f.err != nil {
		return model.Operation{}, fmt.Errorf("deposit: %w", f.err)
	}
	return model.Operation{ID: 1, DestinationAccountID: in.AccountID, AmountMinor: in.AmountMinor}, nil
}

func depositRequestWithKey(path, body, key string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.Header.Set("Idempotency-Key", key)
	return r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{UserID: 1, Role: "admin"}))
}

func TestCreateDepositRejectsBadKey(t *testing.T) {
	for name, key := range map[string]string{
		"empty":    "",
		"too long": strings.Repeat("a", maxIdempotencyKeyLen+1),
		"not utf8": "\xff",
	} {
		t.Run(name, func(t *testing.T) {
			svc := &fakeService{}
			h := NewDepositHandler(svc, slog.New(slog.NewJSONHandler(io.Discard, nil)))
			mux := http.NewServeMux()
			mux.HandleFunc("POST /accounts/{id}/deposits", h.Create)

			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, depositRequestWithKey("/accounts/42/deposits", `{"amount_minor":10000}`, key))

			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", rec.Code)
			}
			if svc.called {
				t.Error("service was called with an invalid key")
			}
		})
	}
}

func TestCreateDeposit(t *testing.T) {
	const body = `{"amount_minor":10000}`
	tests := []struct {
		name string
		path string
		body string
		err  error
		want int
	}{
		{"created", "/accounts/42/deposits", body, nil, http.StatusCreated},
		{"bad id", "/accounts/abc/deposits", body, nil, http.StatusBadRequest},
		{"zero id", "/accounts/0/deposits", body, nil, http.StatusBadRequest},
		{"bad json", "/accounts/42/deposits", `{`, nil, http.StatusBadRequest},
		{"fractional amount", "/accounts/42/deposits", `{"amount_minor":10.5}`, nil, http.StatusBadRequest},
		{"unknown field", "/accounts/42/deposits", `{"amount_minor":1,"currency":"USD"}`, nil, http.StatusBadRequest},
		{"invalid amount", "/accounts/42/deposits", body, model.ErrInvalidAmount, http.StatusBadRequest},
		{"not found", "/accounts/42/deposits", body, model.ErrAccountNotFound, http.StatusNotFound},
		{"inactive", "/accounts/42/deposits", body, model.ErrAccountInactive, http.StatusUnprocessableEntity},
		{"key reused", "/accounts/42/deposits", body, model.ErrIdempotencyKeyReused, http.StatusUnprocessableEntity},
		{"internal", "/accounts/42/deposits", body, errors.New("secret db details"), http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := NewDepositHandler(&fakeService{err: tt.err}, slog.New(slog.NewJSONHandler(io.Discard, nil)))
			mux := http.NewServeMux()
			mux.HandleFunc("POST /accounts/{id}/deposits", h.Create)

			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, depositRequestWithKey(tt.path, tt.body, "key-1"))

			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d, body %s", rec.Code, tt.want, rec.Body)
			}
			if strings.Contains(rec.Body.String(), "secret") {
				t.Fatalf("internal error leaked: %s", rec.Body)
			}
		})
	}
}
