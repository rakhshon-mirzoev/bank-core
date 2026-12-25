package model

import "errors"

// MaxAmountMinor ограничивает одну проводку, чтобы суммы в int64 не переполнялись.
const MaxAmountMinor int64 = 1_000_000_000_000_000

type Side string

const (
	SideDebit  Side = "debit"
	SideCredit Side = "credit"
)

func (s Side) Valid() bool {
	return s == SideDebit || s == SideCredit
}

type Entry struct {
	LedgerAccountID int64
	Side            Side
	AmountMinor     int64
}

type Account struct {
	ID                int64
	CurrencyCode      string
	NormalSide        Side
	CustomerAccountID *int64
}

type AccountType string

const (
	AccountTypeCash       AccountType = "cash"
	AccountTypeFXClearing AccountType = "fx_clearing"
	AccountTypeFeeIncome  AccountType = "fee_income"
)

func (t AccountType) Valid() bool {
	return t == AccountTypeCash || t == AccountTypeFXClearing || t == AccountTypeFeeIncome
}

var (
	ErrNoEntries         = errors.New("ledger: at least two entries required")
	ErrInvalidAmount     = errors.New("ledger: amount must be positive")
	ErrInvalidSide       = errors.New("ledger: invalid side")
	ErrUnbalanced        = errors.New("ledger: debit and credit do not match")
	ErrAccountNotFound   = errors.New("ledger: account not found")
	ErrInsufficientFunds = errors.New("ledger: insufficient funds")
	ErrAlreadyPosted     = errors.New("ledger: operation already posted")
)
