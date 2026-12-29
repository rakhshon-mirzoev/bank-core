package model

import (
	"errors"
	"time"
)

const CurrencyTJS = "TJS"

var (
	ErrUnsupportedPair = errors.New("operations: exactly one currency must be TJS")
	ErrRateNotFound    = errors.New("operations: exchange rate not found")
)

type Rates struct {
	Buy  string
	Sell string
}

type Exchange struct {
	ID                     int64     `json:"id"`
	SourceAccountID        int64     `json:"source_account_id"`
	DestinationAccountID   int64     `json:"destination_account_id"`
	SourceAmountMinor      int64     `json:"source_amount_minor"`
	DestinationAmountMinor int64     `json:"destination_amount_minor"`
	Rate                   string    `json:"rate"`
	Status                 Status    `json:"status"`
	CreatedAt              time.Time `json:"created_at"`
}
