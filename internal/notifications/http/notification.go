package notificationhttp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/rakhshon-mirzoev/bank-core/internal/auth"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/httpx"
	"github.com/rakhshon-mirzoev/bank-core/internal/notifications/model"
)

type Service interface {
	List(ctx context.Context, customerID int64, cursor *int64, limit int) (model.Page, error)
	MarkRead(ctx context.Context, id, customerID int64) error
}

type NotificationHandler struct {
	service Service
	logger  *slog.Logger
}

func NewNotificationHandler(service Service, logger *slog.Logger) *NotificationHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &NotificationHandler{service: service, logger: logger}
}

func (h *NotificationHandler) List(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.CustomerID == nil {
		httpx.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}
	limit, cursor, ok := httpx.PageParams(r.URL.Query())
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, httpx.PageError)
		return
	}

	page, err := h.service.List(r.Context(), *p.CustomerID, cursor, limit)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "list notifications", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "could not get notifications")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *NotificationHandler) MarkRead(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.CustomerID == nil {
		httpx.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid notification id")
		return
	}

	err = h.service.MarkRead(r.Context(), id, *p.CustomerID)
	if errors.Is(err, model.ErrNotFound) {
		httpx.WriteError(w, http.StatusNotFound, "notification not found")
		return
	}
	if err != nil {
		h.logger.ErrorContext(r.Context(), "mark notification read", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "could not update notification")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
