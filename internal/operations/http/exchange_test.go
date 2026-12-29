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

type fakeExchange struct {
	err error
	got service.ExchangeInput
}

func (f *fakeExchange) Exchange(_ context.Context, in service.ExchangeInput) (model.Exchange, error) {
	f.got = in
	if f.err != nil {
		return model.Exchange{}, fmt.Errorf("exchange: %w", f.err)
	}
	return model.Exchange{ID: 1, Rate: "10.6"}, nil
}

const exchangeBody = `{"source_account_id":10,"destination_account_id":20,"amount_minor":10600}`

func postExchange(svc *fakeExchange, p auth.Principal, body, key string) *httptest.ResponseRecorder {
	h := NewExchangeHandler(svc, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	r := httptest.NewRequest(http.MethodPost, "/exchanges", strings.NewReader(body))
	r.Header.Set("Idempotency-Key", key)
	rec := httptest.NewRecorder()
	h.Create(rec, r.WithContext(auth.WithPrincipal(r.Context(), p)))
	return rec
}

func customerPrincipal() auth.Principal {
	customerID := int64(7)
	return auth.Principal{UserID: 1, Role: "customer", CustomerID: &customerID}
}

func TestCreateExchange(t *testing.T) {
	tests := []struct {
		name string
		body string
		key  string
		err  error
		want int
	}{
		{"created", exchangeBody, "key-1", nil, http.StatusCreated},
		{"no key", exchangeBody, "", nil, http.StatusBadRequest},
		{"bad json", `{`, "key-1", nil, http.StatusBadRequest},
		{"rate from client", `{"source_account_id":10,"destination_account_id":20,"amount_minor":1,"rate":"1"}`, "key-1", nil, http.StatusBadRequest},
		{"invalid amount", exchangeBody, "key-1", model.ErrInvalidAmount, http.StatusBadRequest},
		{"same account", exchangeBody, "key-1", model.ErrSameAccount, http.StatusBadRequest},
		{"not found", exchangeBody, "key-1", model.ErrAccountNotFound, http.StatusNotFound},
		{"account inactive", exchangeBody, "key-1", model.ErrAccountInactive, http.StatusUnprocessableEntity},
		{"customer inactive", exchangeBody, "key-1", model.ErrCustomerInactive, http.StatusUnprocessableEntity},
		{"unsupported pair", exchangeBody, "key-1", model.ErrUnsupportedPair, http.StatusUnprocessableEntity},
		{"too small", exchangeBody, "key-1", model.ErrAmountTooSmall, http.StatusUnprocessableEntity},
		{"insufficient funds", exchangeBody, "key-1", model.ErrInsufficientFunds, http.StatusUnprocessableEntity},
		{"key reused", exchangeBody, "key-1", model.ErrIdempotencyKeyReused, http.StatusUnprocessableEntity},
		{"no rate", exchangeBody, "key-1", model.ErrRateNotFound, http.StatusInternalServerError},
		{"internal", exchangeBody, "key-1", errors.New("secret db details"), http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := postExchange(&fakeExchange{err: tt.err}, customerPrincipal(), tt.body, tt.key)
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d, body %s", rec.Code, tt.want, rec.Body)
			}
			if strings.Contains(rec.Body.String(), "secret") {
				t.Fatalf("internal error leaked: %s", rec.Body)
			}
		})
	}
}

func TestCreateExchangePassesInput(t *testing.T) {
	svc := &fakeExchange{}
	postExchange(svc, customerPrincipal(), exchangeBody, "key-1")

	want := service.ExchangeInput{
		UserID: 1, IdempotencyKey: "key-1", CustomerID: 7,
		SourceAccountID: 10, DestinationAccountID: 20, AmountMinor: 10600,
	}
	if svc.got != want {
		t.Errorf("input = %+v, want %+v", svc.got, want)
	}
}

func TestCreateExchangeRequiresCustomer(t *testing.T) {
	rec := postExchange(&fakeExchange{}, auth.Principal{UserID: 1, Role: "customer"}, exchangeBody, "key-1")
	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rec.Code)
	}
}
