package model

import (
	"errors"
	"time"
)

const AccountStatusActive = "active"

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
	DestinationAccountID int64         `json:"destination_account_id"`
	AmountMinor          int64         `json:"amount_minor"`
	CurrencyCode         string        `json:"currency_code"`
	Status               Status        `json:"status"`
	CreatedAt            time.Time     `json:"created_at"`
}

var (
	ErrAccountNotFound = errors.New("operations: account not found")
	ErrAccountInactive = errors.New("operations: account is not active")
	ErrInvalidAmount   = errors.New("operations: invalid amount")
)
