package accounthttp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/rakhshon-mirzoev/bank-core/internal/accounts/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/auth"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/httpx"
)

type AccountService interface {
	OpenAccount(ctx context.Context, customerID int64, currencyCode string) (model.Account, error)
	ListCustomerAccounts(ctx context.Context, customerID int64) ([]model.Account, error)
	Block(ctx context.Context, accountID int64) error
	Unblock(ctx context.Context, accountID int64) error
}

type AccountHandler struct {
	service AccountService
	logger  *slog.Logger
}

func NewAccountHandler(service AccountService, logger *slog.Logger) *AccountHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &AccountHandler{service: service, logger: logger}
}

type openAccountRequest struct {
	CurrencyCode string `json:"currency_code"`
}

func (h *AccountHandler) OpenMyAccount(w http.ResponseWriter, r *http.Request) {
	customerID, ok := currentCustomerID(r)
	if !ok {
		httpx.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}
	h.open(w, r, customerID)
}

func (h *AccountHandler) OpenForCustomer(w http.ResponseWriter, r *http.Request) {
	customerID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || customerID <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid customer id")
		return
	}
	h.open(w, r, customerID)
}

func (h *AccountHandler) ListMyAccounts(w http.ResponseWriter, r *http.Request) {
	customerID, ok := currentCustomerID(r)
	if !ok {
		httpx.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}

	accounts, err := h.service.ListCustomerAccounts(r.Context(), customerID)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "list accounts", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "could not list accounts")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, accounts)
}

func (h *AccountHandler) open(w http.ResponseWriter, r *http.Request, customerID int64) {
	var req openAccountRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !validCurrencyCode(req.CurrencyCode) {
		httpx.WriteError(w, http.StatusBadRequest, "currency_code must be a three-letter uppercase code")
		return
	}

	account, err := h.service.OpenAccount(r.Context(), customerID, req.CurrencyCode)
	if err != nil {
		switch {
		case errors.Is(err, model.ErrCustomerNotFound):
			httpx.WriteError(w, http.StatusNotFound, "customer not found")
		case errors.Is(err, model.ErrCustomerInactive):
			httpx.WriteError(w, http.StatusUnprocessableEntity, "customer is not active")
		case errors.Is(err, model.ErrCurrencyNotFound), errors.Is(err, model.ErrCurrencyInactive):
			httpx.WriteError(w, http.StatusUnprocessableEntity, "currency is not supported")
		default:
			h.logger.ErrorContext(r.Context(), "open account", "error", err)
			httpx.WriteError(w, http.StatusInternalServerError, "could not open account")
		}
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, account)
}

func (h *AccountHandler) Block(w http.ResponseWriter, r *http.Request) {
	h.changeStatus(w, r, h.service.Block)
}

func (h *AccountHandler) Unblock(w http.ResponseWriter, r *http.Request) {
	h.changeStatus(w, r, h.service.Unblock)
}

func (h *AccountHandler) changeStatus(w http.ResponseWriter, r *http.Request, change func(context.Context, int64) error) {
	accountID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || accountID <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid account id")
		return
	}
	err = change(r.Context(), accountID)
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, model.ErrAccountNotFound):
		httpx.WriteError(w, http.StatusNotFound, "account not found")
	case errors.Is(err, model.ErrAccountClosed):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "account is closed")
	default:
		h.logger.ErrorContext(r.Context(), "change account status", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "could not change account status")
	}
}

func currentCustomerID(r *http.Request) (int64, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.CustomerID == nil {
		return 0, false
	}
	return *p.CustomerID, true
}

func validCurrencyCode(code string) bool {
	if len(code) != 3 {
		return false
	}
	for i := range len(code) {
		if code[i] < 'A' || code[i] > 'Z' {
			return false
		}
	}
	return true
}
