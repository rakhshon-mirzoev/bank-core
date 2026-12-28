package usershttp

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rakhshon-mirzoev/bank-core/internal/ratelimit"
	"github.com/rakhshon-mirzoev/bank-core/internal/users/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/users/service"
)

type fakeUsers struct{}

func (fakeUsers) Register(context.Context, service.RegisterInput) (model.User, error) {
	return model.User{}, nil
}

func register(h *UsersHandler, email, ip string) int {
	body := `{"email":"` + email + `","password":"Str0ng-passw0rd!","first_name":"Ali","last_name":"Valiev","inn":"123456789"}`
	r := httptest.NewRequest(http.MethodPost, "/register", strings.NewReader(body))
	r.RemoteAddr = ip + ":5000"
	rec := httptest.NewRecorder()
	h.Register(rec, r)
	return rec.Code
}

func TestRegisterLimit(t *testing.T) {
	h := NewUsersHandler(fakeUsers{}, ratelimit.New(2, time.Minute), slog.New(slog.NewJSONHandler(io.Discard, nil)))
	steps := []struct {
		name, email, ip string
		want            int
	}{
		{"first", "ali@test.local", "10.0.0.1", http.StatusCreated},
		{"second", "vali@test.local", "10.0.0.1", http.StatusCreated},
		{"limit reached with new email", "sami@test.local", "10.0.0.1", http.StatusTooManyRequests},
		{"another ip", "sami@test.local", "10.0.0.2", http.StatusCreated},
	}
	for _, s := range steps {
		if got := register(h, s.email, s.ip); got != s.want {
			t.Errorf("%s: status = %d, want %d", s.name, got, s.want)
		}
	}
}
