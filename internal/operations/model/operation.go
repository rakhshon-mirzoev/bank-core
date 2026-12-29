package model

import (
	"errors"
	"time"
)

const AccountStatusActive = "active"
const CustomerStatusActive = "active"

type OperationType string

const (
	TypeInternalTransfer OperationType = "internal_transfer"
	TypeFXExchange       OperationType = "fx_exchange"
	TypeDeposit          OperationType = "deposit"
)

type Status string

const (
	StatusPending    Status = "pending"
	StatusProcessing Status = "processing"
	StatusCompleted  Status = "completed"
	StatusFailed     Status = "failed"
	StatusCanceled   Status = "canceled"
)

type Operation struct {
	ID                   int64         `json:"id"`
	Type                 OperationType `json:"type"`
	SourceAccountID      *int64        `json:"source_account_id,omitempty"`
	DestinationAccountID int64         `json:"destination_account_id"`
	AmountMinor          int64         `json:"amount_minor"`
	CurrencyCode         string        `json:"currency_code"`
	Status               Status        `json:"status"`
	CreatedAt            time.Time     `json:"created_at"`
}

var (
	ErrAccountNotFound      = errors.New("operations: account not found")
	ErrAccountInactive      = errors.New("operations: account is not active")
	ErrInvalidAmount        = errors.New("operations: invalid amount")
	ErrAmountTooSmall       = errors.New("operations: amount is too small to exchange")
	ErrRecipientNotFound    = errors.New("operations: recipient account not found")
	ErrRecipientInactive    = errors.New("operations: recipient account is not active")
	ErrSameAccount          = errors.New("operations: source and destination are the same")
	ErrCurrencyMismatch     = errors.New("operations: accounts have different currencies")
	ErrInsufficientFunds    = errors.New("operations: insufficient funds")
	ErrIdempotencyKeyReused = errors.New("operations: idempotency key reused with different parameters")
	ErrCustomerInactive     = errors.New("operations: customer is not active")
)

type Account struct {
	ID             int64
	CustomerID     int64
	Status         string
	CurrencyCode   string
	CustomerStatus string
}
