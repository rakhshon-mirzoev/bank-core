package app

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rakhshon-mirzoev/bank-core/internal/auth"
	currencyhttp "github.com/rakhshon-mirzoev/bank-core/internal/currencies/http"
	operationhttp "github.com/rakhshon-mirzoev/bank-core/internal/operations/http"
	usermodel "github.com/rakhshon-mirzoev/bank-core/internal/users/model"
)

type fakeTokens struct{}

func (fakeTokens) Parse(token string) (auth.Principal, error) {
	switch token {
	case usermodel.RoleAdmin, usermodel.RoleCustomer:
		return auth.Principal{UserID: 1, Role: token}, nil
	default:
		return auth.Principal{}, errors.New("bad token")
	}
}

func TestDepositIsAdminOnly(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	h := handlers{deposits: operationhttp.NewDepositHandler(nil, logger)}
	router := routes(h, fakeTokens{}, fakePinger{}, logger)

	tests := []struct {
		name  string
		token string
		want  int
	}{
		{"anonymous", "", http.StatusUnauthorized},
		{"customer", usermodel.RoleCustomer, http.StatusForbidden},
		// Тело пустое: 400 от самой ручки означает, что роль пропустили.
		{"admin", usermodel.RoleAdmin, http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/42/deposits", strings.NewReader(""))
			if tt.token != "" {
				req.Header.Set("Authorization", "Bearer "+tt.token)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d, body %s", rec.Code, tt.want, rec.Body)
			}
		})
	}
}

func TestSetRateIsAdminOnly(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	router := routes(handlers{rates: currencyhttp.NewRateHandler(nil, logger)}, fakeTokens{}, fakePinger{}, logger)

	for token, want := range map[string]int{
		"bad":                  http.StatusUnauthorized,
		usermodel.RoleCustomer: http.StatusForbidden,
		// Тело пустое: 400 от самой ручки означает, что роль пропустили.
		usermodel.RoleAdmin: http.StatusBadRequest,
	} {
		req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/exchange-rates/USD", strings.NewReader(""))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("%s: status = %d, want %d", token, rec.Code, want)
		}
	}
}
