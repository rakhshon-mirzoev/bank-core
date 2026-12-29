package operationhttp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/rakhshon-mirzoev/bank-core/internal/auth"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/httpx"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/service"
)

type ExchangeService interface {
	Exchange(ctx context.Context, in service.ExchangeInput) (model.Exchange, error)
}

type ExchangeHandler struct {
	logger *slog.Logger
	s      ExchangeService
}

func NewExchangeHandler(s ExchangeService, logger *slog.Logger) *ExchangeHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &ExchangeHandler{s: s, logger: logger}
}

type exchangeRequest struct {
	SourceAccountID      int64 `json:"source_account_id"`
	DestinationAccountID int64 `json:"destination_account_id"`
	AmountMinor          int64 `json:"amount_minor"`
}

func (h *ExchangeHandler) Create(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.CustomerID == nil || p.UserID <= 0 {
		httpx.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}

	key, ok := idempotencyKey(r)
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "Idempotency-Key header is required, up to 255 bytes")
		return
	}

	var req exchangeRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid request")
		return
	}

	ex, err := h.s.Exchange(r.Context(), service.ExchangeInput{
		SourceAccountID:      req.SourceAccountID,
		DestinationAccountID: req.DestinationAccountID,
		AmountMinor:          req.AmountMinor,
		UserID:               p.UserID,
		IdempotencyKey:       key,
		CustomerID:           *p.CustomerID,
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, ex)
}

func (h *ExchangeHandler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrInvalidAmount):
		httpx.WriteError(w, http.StatusBadRequest, "amount_minor must be positive and within the limit")
	case errors.Is(err, model.ErrSameAccount):
		httpx.WriteError(w, http.StatusBadRequest, "cannot exchange within the same account")
	case errors.Is(err, model.ErrAccountNotFound):
		httpx.WriteError(w, http.StatusNotFound, "account not found")
	case errors.Is(err, model.ErrAccountInactive):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "account is not active")
	case errors.Is(err, model.ErrInsufficientFunds):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "insufficient funds")
	case errors.Is(err, model.ErrIdempotencyKeyReused):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "Idempotency-Key was already used with different parameters")
	case errors.Is(err, model.ErrCustomerInactive):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "customer is not active")
	case errors.Is(err, model.ErrAmountTooSmall):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "amount is too small to exchange")
	case errors.Is(err, model.ErrUnsupportedPair):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "exactly one of the accounts must be in TJS")
	default:
		h.logger.ErrorContext(r.Context(), "exchange", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "could not exchange")
	}
}
