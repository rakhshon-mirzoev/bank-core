package accounthttp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"unicode/utf8"

	"github.com/rakhshon-mirzoev/bank-core/internal/accounts/model"
)

type AccountService interface {
	OpenAccount(ctx context.Context, customerID int64, currencyCode string) (model.Account, error)
}

type AccountHandler struct {
	service AccountService
	logger  *slog.Logger
}

func NewAccountHandler(service AccountService, logger *slog.Logger) *AccountHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &AccountHandler{
		service: service,
		logger:  logger,
	}
}

type openAccountRequest struct {
	CustomerID   int64  `json:"customer_id"`
	CurrencyCode string `json:"currency_code"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func (h *AccountHandler) OpenAccount(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "method not allowed"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var request openAccountRequest
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON request"})
		return
	}

	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "request must contain one JSON object"})
		} else {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid data after JSON object"})
		}
		return
	}

	if request.CustomerID <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "customer_id must be positive"})
		return
	}
	if !validCurrencyCode(request.CurrencyCode) {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "currency_code must be a three-letter uppercase code"})
		return
	}

	account, err := h.service.OpenAccount(r.Context(), request.CustomerID, request.CurrencyCode)
	if err != nil {
		h.logger.Error("open account failed", "error", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "could not open account"})
		return
	}

	writeJSON(w, http.StatusCreated, account)
}

func validCurrencyCode(code string) bool {
	if utf8.RuneCountInString(code) != 3 {
		return false
	}
	for _, char := range code {
		if char < 'A' || char > 'Z' {
			return false
		}
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Error("write HTTP response", "error", err)
	}
}
