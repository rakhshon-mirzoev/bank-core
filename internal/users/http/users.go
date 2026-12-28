package usershttp

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	customermodel "github.com/rakhshon-mirzoev/bank-core/internal/customers/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/httpx"
	"github.com/rakhshon-mirzoev/bank-core/internal/users/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/users/service"
)

type Service interface {
	Register(ctx context.Context, in service.RegisterInput) (model.User, error)
}

type UsersHandler struct {
	s       Service
	limiter RegisterLimiter
	logger  *slog.Logger
}

type RegisterLimiter interface {
	Allow(key string) bool
}

func NewUsersHandler(s Service, limiter RegisterLimiter, logger *slog.Logger) *UsersHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &UsersHandler{s: s, limiter: limiter, logger: logger}
}

type registerRequest struct {
	Email       string `json:"email"`
	Password    string `json:"password"`
	FirstName   string `json:"first_name"`
	LastName    string `json:"last_name"`
	INN         string `json:"inn"`
	PhoneNumber string `json:"phone_number"`
}

func (r *registerRequest) normalize() {
	r.Email = strings.TrimSpace(r.Email)
	r.FirstName = strings.TrimSpace(r.FirstName)
	r.LastName = strings.TrimSpace(r.LastName)
	r.INN = strings.TrimSpace(r.INN)
	r.PhoneNumber = strings.TrimSpace(r.PhoneNumber)
}

func (r registerRequest) validate() error {
	if err := model.ValidateEmail(r.Email); err != nil {
		return err
	}
	if err := model.ValidatePassword(r.Password); err != nil {
		return err
	}
	if r.FirstName == "" || utf8.RuneCountInString(r.FirstName) > 255 {
		return errors.New("invalid first_name")
	}
	if r.LastName == "" || utf8.RuneCountInString(r.LastName) > 255 {
		return errors.New("invalid last_name")
	}
	if len(r.INN) != 9 || strings.Trim(r.INN, "0123456789") != "" {
		return errors.New("inn must be 9 digits")
	}
	if len(r.PhoneNumber) > 16 {
		return errors.New("invalid phone_number")
	}
	return nil
}

type userResponse struct {
	ID         int64     `json:"id"`
	Email      string    `json:"email"`
	Role       string    `json:"role"`
	Status     string    `json:"status"`
	CustomerID *int64    `json:"customer_id,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

func (h *UsersHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	req.normalize()
	if err := req.validate(); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	key := registerKey(r)
	if !h.limiter.Allow(key) {
		httpx.WriteError(w, http.StatusTooManyRequests, "too many register attempts, try again later")
		return
	}

	user, err := h.s.Register(r.Context(), service.RegisterInput{
		Email:       req.Email,
		Password:    req.Password,
		FirstName:   req.FirstName,
		LastName:    req.LastName,
		INN:         req.INN,
		PhoneNumber: req.PhoneNumber,
	})
	switch {
	case err == nil:
	case errors.Is(err, model.ErrEmailTaken):
		httpx.WriteError(w, http.StatusConflict, "email already registered")
		return
	case errors.Is(err, customermodel.ErrINNTaken):
		httpx.WriteError(w, http.StatusConflict, "inn already registered")
		return
	case errors.Is(err, customermodel.ErrPhoneTaken):
		httpx.WriteError(w, http.StatusConflict, "phone number already registered")
		return
	default:
		h.logger.ErrorContext(r.Context(), "register user", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "failed to register")
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, userResponse{
		ID:         user.ID,
		Email:      user.Email,
		Role:       user.Role,
		Status:     user.Status,
		CustomerID: user.CustomerID,
		CreatedAt:  user.CreatedAt,
	})
}

func registerKey(r *http.Request) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	return ip
}
