package operationhttp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/httpx"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
)

type DepositService interface {
	Deposit(ctx context.Context, accountID, amountMinor int64) (model.Operation, error)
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

	var req depositRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	op, err := h.service.Deposit(r.Context(), accountID, req.AmountMinor)
	if err != nil {
		switch {
		case errors.Is(err, model.ErrInvalidAmount):
			httpx.WriteError(w, http.StatusBadRequest, "amount_minor must be positive and within the limit")
		case errors.Is(err, model.ErrAccountNotFound):
			httpx.WriteError(w, http.StatusNotFound, "account not found")
		case errors.Is(err, model.ErrAccountInactive):
			httpx.WriteError(w, http.StatusUnprocessableEntity, "account is not active")
		default:
			h.logger.ErrorContext(r.Context(), "deposit", "error", err)
			httpx.WriteError(w, http.StatusInternalServerError, "could not deposit")
		}
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, op)
}
