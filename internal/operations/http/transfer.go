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

const maxIdempotencyKeyLen = 255

type TransferService interface {
	Transfer(ctx context.Context, in service.TransferInput) (model.Operation, error)
}

type TransferHandler struct {
	service TransferService
	logger  *slog.Logger
}

func NewTransferHandler(service TransferService, logger *slog.Logger) *TransferHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &TransferHandler{service: service, logger: logger}
}

type transferRequest struct {
	SourceAccountID          int64  `json:"source_account_id"`
	DestinationAccountNumber string `json:"destination_account_number"`
	AmountMinor              int64  `json:"amount_minor"`
}

func (h *TransferHandler) Create(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.CustomerID == nil {
		httpx.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}

	key, ok := idempotencyKey(r)
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "Idempotency-Key header is required, up to 255 bytes")
		return
	}

	var req transferRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	op, err := h.service.Transfer(r.Context(), service.TransferInput{
		UserID:            p.UserID,
		IdempotencyKey:    key,
		CustomerID:        *p.CustomerID,
		SourceAccountID:   req.SourceAccountID,
		DestinationNumber: req.DestinationAccountNumber,
		AmountMinor:       req.AmountMinor,
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, op)
}

func (h *TransferHandler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrInvalidAmount):
		httpx.WriteError(w, http.StatusBadRequest, "amount_minor must be positive and within the limit")
	case errors.Is(err, model.ErrSameAccount):
		httpx.WriteError(w, http.StatusBadRequest, "cannot transfer to the same account")
	case errors.Is(err, model.ErrAccountNotFound):
		httpx.WriteError(w, http.StatusNotFound, "source account not found")
	case errors.Is(err, model.ErrRecipientNotFound):
		httpx.WriteError(w, http.StatusNotFound, "recipient account not found")
	case errors.Is(err, model.ErrAccountInactive):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "source account is not active")
	case errors.Is(err, model.ErrRecipientInactive):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "recipient account is not active")
	case errors.Is(err, model.ErrCurrencyMismatch):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "accounts have different currencies")
	case errors.Is(err, model.ErrInsufficientFunds):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "insufficient funds")
	case errors.Is(err, model.ErrIdempotencyKeyReused):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "Idempotency-Key was already used with different parameters")
	case errors.Is(err, model.ErrCustomerInactive):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "customer is not active")
	default:
		h.logger.ErrorContext(r.Context(), "transfer", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "could not transfer")
	}
}
