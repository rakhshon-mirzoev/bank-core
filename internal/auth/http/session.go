package authhttp

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/rakhshon-mirzoev/bank-core/internal/auth/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/httpx"
)

type SessionService interface {
	Login(ctx context.Context, email, password string) (model.Tokens, error)
	Refresh(ctx context.Context, refreshToken string) (model.Tokens, error)
	Logout(ctx context.Context, refreshToken string) error
}

type LoginLimiter interface {
	Allow(key string) bool
	Reset(key string)
}

type SessionHandler struct {
	s       SessionService
	limiter LoginLimiter
	logger  *slog.Logger
}

func NewSessionHandler(s SessionService, limiter LoginLimiter, logger *slog.Logger) *SessionHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &SessionHandler{s: s, limiter: limiter, logger: logger}
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

type tokenResponse struct {
	AccessToken      string    `json:"access_token"`
	TokenType        string    `json:"token_type"`
	ExpiresIn        int64     `json:"expires_in"`
	RefreshToken     string    `json:"refresh_token"`
	RefreshExpiresAt time.Time `json:"refresh_expires_at"`
}

func (h *SessionHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Email = strings.TrimSpace(req.Email)
	if req.Email == "" || req.Password == "" {
		httpx.WriteError(w, http.StatusBadRequest, "email and password are required")
		return
	}

	key := loginKey(r, req.Email)
	if !h.limiter.Allow(key) {
		httpx.WriteError(w, http.StatusTooManyRequests, "too many login attempts, try again later")
		return
	}

	tokens, err := h.s.Login(r.Context(), req.Email, req.Password)
	if err != nil {
		h.writeSessionError(w, r, err)
		return
	}
	h.limiter.Reset(key)
	writeTokens(w, tokens)
}

func (h *SessionHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	tokens, err := h.s.Refresh(r.Context(), req.RefreshToken)
	if err != nil {
		h.writeSessionError(w, r, err)
		return
	}
	writeTokens(w, tokens)
}

func (h *SessionHandler) Logout(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := h.s.Logout(r.Context(), req.RefreshToken); err != nil {
		h.logger.ErrorContext(r.Context(), "logout", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "failed to logout")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *SessionHandler) writeSessionError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrInvalidCredentials):
		httpx.WriteError(w, http.StatusUnauthorized, "invalid email or password")
	case errors.Is(err, model.ErrInvalidRefreshToken):
		httpx.WriteError(w, http.StatusUnauthorized, "invalid refresh token")
	case errors.Is(err, model.ErrUserBlocked):
		httpx.WriteError(w, http.StatusForbidden, "user is blocked")
	default:
		h.logger.ErrorContext(r.Context(), "session", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal error")
	}
}

func writeTokens(w http.ResponseWriter, t model.Tokens) {
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, tokenResponse{
		AccessToken:      t.AccessToken,
		TokenType:        "Bearer",
		ExpiresIn:        int64(time.Until(t.AccessExpiresAt).Seconds()),
		RefreshToken:     t.RefreshToken,
		RefreshExpiresAt: t.RefreshExpiresAt,
	})
}

func loginKey(r *http.Request, email string) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	return strings.ToLower(email) + "|" + ip
}
