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
