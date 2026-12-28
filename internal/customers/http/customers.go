package customershttp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/rakhshon-mirzoev/bank-core/internal/customers/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/httpx"
)

type Service interface {
	CreateCustomer(context.Context, model.Customer) (model.Customer, error)
	Block(context.Context, int64) error
	Unblock(context.Context, int64) error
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

type createCustomerRequest struct {
	FirstName   string `json:"first_name"`
	LastName    string `json:"last_name"`
	PhoneNumber string `json:"phone_number"`
	INN         string `json:"inn"`
}

func (r *createCustomerRequest) normalize() {
	r.FirstName = strings.TrimSpace(r.FirstName)
	r.LastName = strings.TrimSpace(r.LastName)
	r.PhoneNumber = strings.TrimSpace(r.PhoneNumber)
	r.INN = strings.TrimSpace(r.INN)
}

func (r createCustomerRequest) validate() error {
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

func (h *CustomersHandler) CreateCustomer(w http.ResponseWriter, r *http.Request) {
	var req createCustomerRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.normalize()
	if err := req.validate(); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	cus, err := h.s.CreateCustomer(r.Context(), model.Customer{
		FirstName:   req.FirstName,
		LastName:    req.LastName,
		INN:         req.INN,
		PhoneNumber: req.PhoneNumber,
	})
	if err != nil {
		switch {
		case errors.Is(err, model.ErrINNTaken):
			httpx.WriteError(w, http.StatusConflict, "inn already registered")
		case errors.Is(err, model.ErrPhoneTaken):
			httpx.WriteError(w, http.StatusConflict, "phone number already registered")
		default:
			h.logger.ErrorContext(r.Context(), "create customer", "error", err)
			httpx.WriteError(w, http.StatusInternalServerError, "failed to create customer")
		}
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, cus)
}

func (h *CustomersHandler) Block(w http.ResponseWriter, r *http.Request) {
	h.changeStatus(w, r, h.s.Block)
}

func (h *CustomersHandler) Unblock(w http.ResponseWriter, r *http.Request) {
	h.changeStatus(w, r, h.s.Unblock)
}

func (h *CustomersHandler) changeStatus(w http.ResponseWriter, r *http.Request, change func(context.Context, int64) error) {
	customerID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || customerID <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid customer id")
		return
	}
	err = change(r.Context(), customerID)
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, model.ErrCustomerNotFound):
		httpx.WriteError(w, http.StatusNotFound, "customer not found")
	default:
		h.logger.ErrorContext(r.Context(), "change customer status", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal server error")
	}
}
