package authhttp

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rakhshon-mirzoev/bank-core/internal/auth/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/ratelimit"
)

type fakeSessions struct{ SessionService }

func (fakeSessions) Login(_ context.Context, _, password string) (model.Tokens, error) {
	if password != "right" {
		return model.Tokens{}, model.ErrInvalidCredentials
	}
	return model.Tokens{}, nil
}

func login(h *SessionHandler, email, password, ip string) int {
	r := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"email":"`+email+`","password":"`+password+`"}`))
	r.RemoteAddr = ip + ":5000"
	rec := httptest.NewRecorder()
	h.Login(rec, r)
	return rec.Code
}

func newHandler() *SessionHandler {
	return NewSessionHandler(fakeSessions{}, ratelimit.New(2, time.Minute), slog.New(slog.NewJSONHandler(io.Discard, nil)))
}

func TestLoginLimit(t *testing.T) {
	h := newHandler()
	steps := []struct {
		name, email, password, ip string
		want                      int
	}{
		{"first wrong", "ali@test.local", "wrong", "10.0.0.1", http.StatusUnauthorized},
		{"same email in upper case", "ALI@test.local", "wrong", "10.0.0.1", http.StatusUnauthorized},
		{"limit reached even with right password", "ali@test.local", "right", "10.0.0.1", http.StatusTooManyRequests},
		{"another ip", "ali@test.local", "right", "10.0.0.2", http.StatusOK},
		{"another email", "vali@test.local", "right", "10.0.0.1", http.StatusOK},
	}
	for _, s := range steps {
		if got := login(h, s.email, s.password, s.ip); got != s.want {
			t.Errorf("%s: status = %d, want %d", s.name, got, s.want)
		}
	}
}

func TestLoginSuccessResetsLimit(t *testing.T) {
	h := newHandler()
	for i, password := range []string{"wrong", "right", "wrong", "right"} {
		if got := login(h, "ali@test.local", password, "10.0.0.1"); got == http.StatusTooManyRequests {
			t.Fatalf("attempt %d: status = 429, want no limit", i+1)
		}
	}
}
