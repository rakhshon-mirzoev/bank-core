package model

import (
	"errors"
	"time"
)

const CustomerStatusActive = "active"

var (
	ErrCustomerNotFound = errors.New("customer not found")
	ErrCustomerInactive = errors.New("customer is not active")
	ErrCurrencyNotFound = errors.New("currency not found")
	ErrCurrencyInactive = errors.New("currency is not active")
)

type Account struct {
	ID                int64     `json:"id"`
	CustomerID        int64     `json:"customer_id"`
	AccountNumber     string    `json:"account_number"`
	CurrencyCode      string    `json:"currency_code"`
	Status            string    `json:"status"`
	BalanceMinorUnits int64     `json:"balance_minor_units"`
	CreatedAt         time.Time `json:"created_at"`
}
