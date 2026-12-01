package customershttp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/rakhshon-mirzoev/bank-core/internal/customers/model"
)

type Service interface {
	CreateCustomer(context.Context, model.Customer) (model.Customer, error)
}

type CustomersHandler struct {
	s      Service
	logger *slog.Logger
}

func NewCustomersHandler(s Service, logger *slog.Logger) *CustomersHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &CustomersHandler{s: s, logger: logger}
}

type errorResponse struct {
	Error string `json:"error"`
}

type createCustomerRequest struct {
	FirstName   string `json:"first_name"`
	LastName    string `json:"last_name"`
	PhoneNumber string `json:"phone_number"`
	INN         string `json:"inn"`
}

func (h *CustomersHandler) CreateCustomer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "method not allowed"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var request createCustomerRequest
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid request"})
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

	cus, err := h.s.CreateCustomer(r.Context(), model.Customer{
		FirstName:   request.FirstName,
		LastName:    request.LastName,
		INN:         request.INN,
		PhoneNumber: request.PhoneNumber,
	})
	if err != nil {
		h.logger.Error("create customer", "error", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "failed to create customer"})
		return
	}

	writeJSON(w, http.StatusOK, cus)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("write HTTP response", "error", err)
	}
}
