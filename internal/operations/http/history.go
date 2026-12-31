package operationhttp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/rakhshon-mirzoev/bank-core/internal/auth"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/httpx"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/service"
)

type HistoryService interface {
	History(ctx context.Context, in service.HistoryInput) (model.HistoryPage, error)
}

type HistoryHandler struct {
	service HistoryService
	logger  *slog.Logger
}

func NewHistoryHandler(service HistoryService, logger *slog.Logger) *HistoryHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &HistoryHandler{service: service, logger: logger}
}

func (h *HistoryHandler) List(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.CustomerID == nil {
		httpx.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}

	accountID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || accountID <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid account id")
		return
	}
	limit, cursor, ok := httpx.PageParams(r.URL.Query())
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, httpx.PageError)
		return
	}

	history, err := h.service.History(r.Context(), service.HistoryInput{
		AccountID:  accountID,
		CustomerID: *p.CustomerID,
		Cursor:     cursor,
		Limit:      limit,
	})
	if errors.Is(err, model.ErrAccountNotFound) {
		httpx.WriteError(w, http.StatusNotFound, "account not found")
		return
	}
	if err != nil {
		h.logger.ErrorContext(r.Context(), "history", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "could not get operations")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, history)
}
