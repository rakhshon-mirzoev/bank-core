package currencyhttp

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
	"github.com/rakhshon-mirzoev/bank-core/internal/currencies/model"
)

type fakeRates struct {
	err error
	got model.ExchangeRate
}

func (f *fakeRates) SetRate(_ context.Context, rate model.ExchangeRate) (model.ExchangeRate, error) {
	f.got = rate
	if f.err != nil {
		return model.ExchangeRate{}, fmt.Errorf("set rate: %w", f.err)
	}
	return rate, nil
}

func TestSetRate(t *testing.T) {
	const body = `{"buy_rate":"10.50","sell_rate":"10.60"}`
	tests := []struct {
		name string
		body string
		err  error
		want int
	}{
		{"ok", body, nil, http.StatusOK},
		{"bad json", `{`, nil, http.StatusBadRequest},
		{"rate as number", `{"buy_rate":10.50,"sell_rate":10.60}`, nil, http.StatusBadRequest},
		{"invalid rate", body, model.ErrInvalidRate, http.StatusBadRequest},
		{"sell below buy", body, model.ErrSellBelowBuy, http.StatusBadRequest},
		{"base currency", body, model.ErrBaseCurrency, http.StatusBadRequest},
		{"not found", body, model.ErrCurrencyNotFound, http.StatusNotFound},
		{"not active", body, model.ErrCurrencyNotActive, http.StatusUnprocessableEntity},
		{"internal", body, errors.New("secret db details"), http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &fakeRates{err: tt.err}
			h := NewRateHandler(svc, slog.New(slog.NewJSONHandler(io.Discard, nil)))
			mux := http.NewServeMux()
			mux.HandleFunc("PUT /exchange-rates/{currency}", h.Set)

			r := httptest.NewRequest(http.MethodPut, "/exchange-rates/USD", strings.NewReader(tt.body))
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{UserID: 1, Role: "admin"})))

			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d, body %s", rec.Code, tt.want, rec.Body)
			}
			if strings.Contains(rec.Body.String(), "secret") {
				t.Fatalf("internal error leaked: %s", rec.Body)
			}
			want := model.ExchangeRate{CurrencyCode: "USD", BuyRate: "10.50", SellRate: "10.60"}
			if tt.want == http.StatusOK && svc.got != want {
				t.Errorf("rate = %+v, want %+v", svc.got, want)
			}
		})
	}
}
