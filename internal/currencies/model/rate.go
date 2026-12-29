package model

import (
	"errors"
	"time"
)

const BaseCurrency = "TJS"

var (
	ErrInvalidRate  = errors.New("rate must be a positive decimal number")
	ErrSellBelowBuy = errors.New("sell rate is lower than buy rate")
	ErrBaseCurrency = errors.New("base currency has no rate")
)

type ExchangeRate struct {
	CurrencyCode string    `json:"currency_code"`
	BuyRate      string    `json:"buy_rate"`
	SellRate     string    `json:"sell_rate"`
	UpdatedAt    time.Time `json:"updated_at"`
}
