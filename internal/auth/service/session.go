package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/rakhshon-mirzoev/bank-core/internal/auth"
	"github.com/rakhshon-mirzoev/bank-core/internal/auth/model"
	usermodel "github.com/rakhshon-mirzoev/bank-core/internal/users/model"
)

type UserReader interface {
	GetByEmail(ctx context.Context, email string) (usermodel.User, error)
	GetByID(ctx context.Context, id int64) (usermodel.User, error)
}

type RefreshTokenRepository interface {
	Create(ctx context.Context, userID int64, hash []byte, familyID string, expiresAt time.Time) (model.RefreshToken, error)
	GetByHashForUpdate(ctx context.Context, hash []byte) (model.RefreshToken, error)
	MarkReplaced(ctx context.Context, id, replacedBy int64) error
	RevokeFamily(ctx context.Context, familyID string) error
}

type TxManager interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}

type TokenIssuer interface {
	Issue(p auth.Principal) (token string, expiresAt time.Time, err error)
}

const refreshTokenBytes = 32

type SessionService struct {
	users      UserReader
	refresh    RefreshTokenRepository
	tx         TxManager
	tokens     TokenIssuer
	refreshTTL time.Duration
	logger     *slog.Logger
	now        func() time.Time
	dummyHash  []byte
}

func NewSessionService(
	users UserReader,
	refresh RefreshTokenRepository,
	tx TxManager,
	tokens TokenIssuer,
	refreshTTL time.Duration,
	logger *slog.Logger,
) (*SessionService, error) {
	if refreshTTL <= 0 {
		return nil, errors.New("refresh token ttl must be > 0")
	}
	if logger == nil {
		logger = slog.Default()
	}
	dummyHash, err := bcrypt.GenerateFromPassword([]byte(rand.Text()), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("generate dummy hash: %w", err)
	}
	return &SessionService{
		users:      users,
		refresh:    refresh,
		tx:         tx,
		tokens:     tokens,
		refreshTTL: refreshTTL,
		logger:     logger,
		now:        time.Now,
		dummyHash:  dummyHash,
	}, nil
}

func (s *SessionService) Login(ctx context.Context, email, password string) (model.Tokens, error) {
	user, err := s.users.GetByEmail(ctx, email)
	if errors.Is(err, usermodel.ErrUserNotFound) {
		_ = bcrypt.CompareHashAndPassword(s.dummyHash, []byte(password))
		return model.Tokens{}, model.ErrInvalidCredentials
	}
	if err != nil {
		return model.Tokens{}, fmt.Errorf("login: %w", err)
	}

	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		return model.Tokens{}, model.ErrInvalidCredentials
	}

	if user.Status != usermodel.StatusActive {
		return model.Tokens{}, model.ErrUserBlocked
	}

	tokens, _, err := s.issue(ctx, user, "")
	if err != nil {
		return model.Tokens{}, fmt.Errorf("login: %w", err)
	}
	return tokens, nil
}

func (s *SessionService) Refresh(ctx context.Context, rawToken string) (model.Tokens, error) {
	hash, ok := hashRefreshToken(rawToken)
	if !ok {
		return model.Tokens{}, model.ErrInvalidRefreshToken
	}

	var (
		tokens   model.Tokens
		reused   bool
		inactive bool
		userID   int64
	)
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		old, err := s.refresh.GetByHashForUpdate(ctx, hash)
		if errors.Is(err, model.ErrRefreshTokenNotFound) {
			return model.ErrInvalidRefreshToken
		}
		if err != nil {
			return err
		}
		userID = old.UserID

		if old.RevokedAt != nil {
			reused = true
			return s.refresh.RevokeFamily(ctx, old.FamilyID)
		}
		if !s.now().Before(old.ExpiresAt) {
			return model.ErrInvalidRefreshToken
		}

		user, err := s.users.GetByID(ctx, old.UserID)
		if err != nil {
			return err
		}
		if user.Status != usermodel.StatusActive {
			inactive = true
			return s.refresh.RevokeFamily(ctx, old.FamilyID)
		}

		var next model.RefreshToken
		tokens, next, err = s.issue(ctx, user, old.FamilyID)
		if err != nil {
			return err
		}
		return s.refresh.MarkReplaced(ctx, old.ID, next.ID)
	})
	switch {
	case err != nil:
		return model.Tokens{}, fmt.Errorf("refresh: %w", err)
	case reused:
		s.logger.WarnContext(ctx, "refresh token reuse detected, family revoked", "user_id", userID)
		return model.Tokens{}, model.ErrInvalidRefreshToken
	case inactive:
		return model.Tokens{}, model.ErrUserBlocked
	}
	return tokens, nil
}

func (s *SessionService) Logout(ctx context.Context, rawToken string) error {
	hash, ok := hashRefreshToken(rawToken)
	if !ok {
		return nil
	}
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		t, err := s.refresh.GetByHashForUpdate(ctx, hash)
		if errors.Is(err, model.ErrRefreshTokenNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		return s.refresh.RevokeFamily(ctx, t.FamilyID)
	})
	if err != nil {
		return fmt.Errorf("logout: %w", err)
	}
	return nil
}

func (s *SessionService) issue(ctx context.Context, user usermodel.User, familyID string) (model.Tokens, model.RefreshToken, error) {
	raw, hash, err := newRefreshToken()
	if err != nil {
		return model.Tokens{}, model.RefreshToken{}, err
	}

	refreshExpiresAt := s.now().Add(s.refreshTTL)
	stored, err := s.refresh.Create(ctx, user.ID, hash, familyID, refreshExpiresAt)
	if err != nil {
		return model.Tokens{}, model.RefreshToken{}, err
	}

	access, accessExpiresAt, err := s.tokens.Issue(auth.Principal{
		UserID:     user.ID,
		Role:       user.Role,
		CustomerID: user.CustomerID,
	})
	if err != nil {
		return model.Tokens{}, model.RefreshToken{}, err
	}

	return model.Tokens{
		AccessToken:      access,
		AccessExpiresAt:  accessExpiresAt,
		RefreshToken:     raw,
		RefreshExpiresAt: refreshExpiresAt,
	}, stored, nil
}

func newRefreshToken() (raw string, hash []byte, err error) {
	b := make([]byte, refreshTokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", nil, fmt.Errorf("generate refresh token: %w", err)
	}
	sum := sha256.Sum256(b)
	return base64.RawURLEncoding.EncodeToString(b), sum[:], nil
}

func hashRefreshToken(raw string) ([]byte, bool) {
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || len(b) != refreshTokenBytes {
		return nil, false
	}
	sum := sha256.Sum256(b)
	return sum[:], true
}
