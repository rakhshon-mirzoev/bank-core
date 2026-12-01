package model

import "time"

type Account struct {
	ID                int64     `json:"id"`
	CustomerID        int64     `json:"customer_id"`
	AccountNumber     string    `json:"account_number"`
	CurrencyCode      string    `json:"currency_code"`
	Status            string    `json:"status"`
	BalanceMinorUnits int64     `json:"balance_minor_units"`
	CreatedAt         time.Time `json:"created_at"`
}
