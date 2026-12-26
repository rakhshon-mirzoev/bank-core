package operationhttp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"unicode/utf8"

	"github.com/rakhshon-mirzoev/bank-core/internal/auth"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/httpx"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/service"
)

type DepositService interface {
	Deposit(ctx context.Context, in service.DepositInput) (model.Operation, error)
}

type DepositHandler struct {
	service DepositService
	logger  *slog.Logger
}

func NewDepositHandler(service DepositService, logger *slog.Logger) *DepositHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &DepositHandler{service: service, logger: logger}
}

type depositRequest struct {
	AmountMinor int64 `json:"amount_minor"`
}

func (h *DepositHandler) Create(w http.ResponseWriter, r *http.Request) {
	accountID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || accountID <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid account id")
		return
	}
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.UserID == 0 {
		httpx.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}

	key, ok := idempotencyKey(r)
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "Idempotency-Key header is required, up to 255 bytes")
		return
	}

	var req depositRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	op, err := h.service.Deposit(r.Context(), service.DepositInput{
		UserID:         p.UserID,
		IdempotencyKey: key,
		AccountID:      accountID,
		AmountMinor:    req.AmountMinor,
	})
	if err != nil {
		switch {
		case errors.Is(err, model.ErrInvalidAmount):
			httpx.WriteError(w, http.StatusBadRequest, "amount_minor must be positive and within the limit")
		case errors.Is(err, model.ErrAccountNotFound):
			httpx.WriteError(w, http.StatusNotFound, "account not found")
		case errors.Is(err, model.ErrAccountInactive):
			httpx.WriteError(w, http.StatusUnprocessableEntity, "account is not active")
		case errors.Is(err, model.ErrIdempotencyKeyReused):
			httpx.WriteError(w, http.StatusUnprocessableEntity, "Idempotency-Key was already used with different parameters")
		default:
			h.logger.ErrorContext(r.Context(), "deposit", "error", err)
			httpx.WriteError(w, http.StatusInternalServerError, "could not deposit")
		}
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, op)
}

func idempotencyKey(r *http.Request) (string, bool) {
	key := r.Header.Get("Idempotency-Key")
	if key == "" || len(key) > maxIdempotencyKeyLen || !utf8.ValidString(key) {
		return "", false
	}
	return key, true
}
