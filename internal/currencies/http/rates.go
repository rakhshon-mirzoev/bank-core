package currencyhttp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/rakhshon-mirzoev/bank-core/internal/auth"
	"github.com/rakhshon-mirzoev/bank-core/internal/currencies/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/httpx"
)

type RateService interface {
	SetRate(ctx context.Context, rate model.ExchangeRate) (model.ExchangeRate, error)
}

type RateHandler struct {
	service RateService
	logger  *slog.Logger
}

func NewRateHandler(service RateService, logger *slog.Logger) *RateHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &RateHandler{service: service, logger: logger}
}

type setRateRequest struct {
	BuyRate  string `json:"buy_rate"`
	SellRate string `json:"sell_rate"`
}

func (h *RateHandler) Set(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}

	var req setRateRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	rate, err := h.service.SetRate(r.Context(), model.ExchangeRate{
		CurrencyCode: r.PathValue("currency"),
		BuyRate:      req.BuyRate,
		SellRate:     req.SellRate,
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	h.logger.InfoContext(r.Context(), "exchange rate changed",
		"user_id", p.UserID, "currency", rate.CurrencyCode, "buy_rate", rate.BuyRate, "sell_rate", rate.SellRate)
	httpx.WriteJSON(w, http.StatusOK, rate)
}

func (h *RateHandler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrInvalidRate):
		httpx.WriteError(w, http.StatusBadRequest, "buy_rate and sell_rate must be positive decimal strings, up to 10 digits after the point")
	case errors.Is(err, model.ErrSellBelowBuy):
		httpx.WriteError(w, http.StatusBadRequest, "sell_rate must not be lower than buy_rate")
	case errors.Is(err, model.ErrBaseCurrency):
		httpx.WriteError(w, http.StatusBadRequest, "TJS is the base currency and has no rate")
	case errors.Is(err, model.ErrCurrencyNotFound):
		httpx.WriteError(w, http.StatusNotFound, "currency not found")
	case errors.Is(err, model.ErrCurrencyNotActive):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "currency is not active")
	default:
		h.logger.ErrorContext(r.Context(), "set exchange rate", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "could not set exchange rate")
	}
}
