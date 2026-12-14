package service

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/rakhshon-mirzoev/bank-core/internal/auth"
	"github.com/rakhshon-mirzoev/bank-core/internal/auth/model"
	usermodel "github.com/rakhshon-mirzoev/bank-core/internal/users/model"
)

// --- фейки ---

type fakeUsers struct{ byID map[int64]usermodel.User }

func (f *fakeUsers) GetByEmail(_ context.Context, email string) (usermodel.User, error) {
	for _, u := range f.byID {
		if u.Email == email {
			return u, nil
		}
	}
	return usermodel.User{}, usermodel.ErrUserNotFound
}

func (f *fakeUsers) GetByID(_ context.Context, id int64) (usermodel.User, error) {
	u, ok := f.byID[id]
	if !ok {
		return usermodel.User{}, usermodel.ErrUserNotFound
	}
	return u, nil
}

type storedToken struct {
	model.RefreshToken
	hash []byte
}

type fakeRefresh struct {
	tokens   []*storedToken
	families int
}

func (f *fakeRefresh) Create(_ context.Context, userID int64, hash []byte, familyID string, exp time.Time) (model.RefreshToken, error) {
	if familyID == "" {
		f.families++
		familyID = string(rune('A' + f.families))
	}
	t := &storedToken{RefreshToken: model.RefreshToken{ID: int64(len(f.tokens) + 1), UserID: userID, FamilyID: familyID, ExpiresAt: exp}, hash: hash}
	f.tokens = append(f.tokens, t)
	return t.RefreshToken, nil
}

func (f *fakeRefresh) GetByHashForUpdate(_ context.Context, hash []byte) (model.RefreshToken, error) {
	for _, t := range f.tokens {
		if bytes.Equal(t.hash, hash) {
			return t.RefreshToken, nil
		}
	}
	return model.RefreshToken{}, model.ErrRefreshTokenNotFound
}

func (f *fakeRefresh) MarkReplaced(_ context.Context, id, _ int64) error {
	now := time.Now()
	f.tokens[id-1].RevokedAt = &now
	return nil
}

func (f *fakeRefresh) RevokeFamily(_ context.Context, family string) error {
	now := time.Now()
	for _, t := range f.tokens {
		if t.FamilyID == family && t.RevokedAt == nil {
			t.RevokedAt = &now
		}
	}
	return nil
}

func (f *fakeRefresh) active() int {
	n := 0
	for _, t := range f.tokens {
		if t.RevokedAt == nil {
			n++
		}
	}
	return n
}

type fakeTx struct{}

func (fakeTx) WithinTx(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }

type fakeIssuer struct{}

func (fakeIssuer) Issue(p auth.Principal) (string, time.Time, error) {
	return "access-for-" + p.Role, time.Now().Add(time.Minute), nil
}

// --- тесты ---

func newTestService(t *testing.T, status string) (*SessionService, *fakeUsers, *fakeRefresh) {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte("correct-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	cid := int64(10)
	users := &fakeUsers{byID: map[int64]usermodel.User{
		1: {ID: 1, Email: "a@b.com", PasswordHash: string(hash), Role: usermodel.RoleCustomer, Status: status, CustomerID: &cid},
	}}
	refresh := &fakeRefresh{}
	s, err := NewSessionService(users, refresh, fakeTx{}, fakeIssuer{}, time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s, users, refresh
}

func TestLogin(t *testing.T) {
	ctx := context.Background()

	t.Run("ok", func(t *testing.T) {
		s, _, refresh := newTestService(t, usermodel.StatusActive)
		tokens, err := s.Login(ctx, "a@b.com", "correct-password")
		if err != nil {
			t.Fatal(err)
		}
		if tokens.AccessToken == "" || tokens.RefreshToken == "" {
			t.Fatalf("tokens = %+v", tokens)
		}
		if refresh.active() != 1 {
			t.Errorf("active refresh tokens = %d, want 1", refresh.active())
		}
	})

	t.Run("wrong password and unknown email look the same", func(t *testing.T) {
		s, _, _ := newTestService(t, usermodel.StatusActive)
		_, err1 := s.Login(ctx, "a@b.com", "wrong-password")
		_, err2 := s.Login(ctx, "nobody@b.com", "whatever-pass")
		if !errors.Is(err1, model.ErrInvalidCredentials) || !errors.Is(err2, model.ErrInvalidCredentials) {
			t.Fatalf("errors = %v / %v, want ErrInvalidCredentials", err1, err2)
		}
	})

	t.Run("blocked user", func(t *testing.T) {
		s, _, _ := newTestService(t, usermodel.StatusBlocked)
		if _, err := s.Login(ctx, "a@b.com", "correct-password"); !errors.Is(err, model.ErrUserBlocked) {
			t.Fatalf("error = %v, want ErrUserBlocked", err)
		}
	})

	t.Run("blocked user with wrong password does not reveal status", func(t *testing.T) {
		s, _, _ := newTestService(t, usermodel.StatusBlocked)
		if _, err := s.Login(ctx, "a@b.com", "wrong-password"); !errors.Is(err, model.ErrInvalidCredentials) {
			t.Fatalf("error = %v, want ErrInvalidCredentials", err)
		}
	})
}

func TestRefreshRotation(t *testing.T) {
	ctx := context.Background()
	s, _, refresh := newTestService(t, usermodel.StatusActive)

	first, err := s.Login(ctx, "a@b.com", "correct-password")
	if err != nil {
		t.Fatal(err)
	}

	second, err := s.Refresh(ctx, first.RefreshToken)
	if err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}
	if second.RefreshToken == first.RefreshToken {
		t.Fatal("refresh token was not rotated")
	}
	if refresh.active() != 1 {
		t.Fatalf("active tokens = %d, want 1 (old one revoked)", refresh.active())
	}

	// Повтор старого токена = кража: отзывается вся семья, включая свежий.
	if _, err := s.Refresh(ctx, first.RefreshToken); !errors.Is(err, model.ErrInvalidRefreshToken) {
		t.Fatalf("reuse error = %v, want ErrInvalidRefreshToken", err)
	}
	if refresh.active() != 0 {
		t.Fatalf("active tokens = %d, want 0 after reuse", refresh.active())
	}
	if _, err := s.Refresh(ctx, second.RefreshToken); !errors.Is(err, model.ErrInvalidRefreshToken) {
		t.Fatalf("second token after reuse: error = %v, want ErrInvalidRefreshToken", err)
	}
}

func TestRefreshRejects(t *testing.T) {
	ctx := context.Background()

	t.Run("malformed", func(t *testing.T) {
		s, _, _ := newTestService(t, usermodel.StatusActive)
		if _, err := s.Refresh(ctx, "garbage"); !errors.Is(err, model.ErrInvalidRefreshToken) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("expired", func(t *testing.T) {
		s, _, _ := newTestService(t, usermodel.StatusActive)
		tokens, _ := s.Login(ctx, "a@b.com", "correct-password")
		s.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
		if _, err := s.Refresh(ctx, tokens.RefreshToken); !errors.Is(err, model.ErrInvalidRefreshToken) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("user blocked after login", func(t *testing.T) {
		s, users, refresh := newTestService(t, usermodel.StatusActive)
		tokens, _ := s.Login(ctx, "a@b.com", "correct-password")
		u := users.byID[1]
		u.Status = usermodel.StatusBlocked
		users.byID[1] = u

		if _, err := s.Refresh(ctx, tokens.RefreshToken); !errors.Is(err, model.ErrUserBlocked) {
			t.Fatalf("error = %v, want ErrUserBlocked", err)
		}
		if refresh.active() != 0 {
			t.Errorf("active tokens = %d, want 0", refresh.active())
		}
	})
}

func TestLogout(t *testing.T) {
	ctx := context.Background()
	s, _, refresh := newTestService(t, usermodel.StatusActive)
	tokens, _ := s.Login(ctx, "a@b.com", "correct-password")

	if err := s.Logout(ctx, tokens.RefreshToken); err != nil {
		t.Fatal(err)
	}
	if refresh.active() != 0 {
		t.Fatalf("active tokens = %d, want 0", refresh.active())
	}
	if err := s.Logout(ctx, tokens.RefreshToken); err != nil {
		t.Fatalf("second logout must be idempotent, got %v", err)
	}
	if _, err := s.Refresh(ctx, tokens.RefreshToken); !errors.Is(err, model.ErrInvalidRefreshToken) {
		t.Fatalf("refresh after logout: %v", err)
	}
}
