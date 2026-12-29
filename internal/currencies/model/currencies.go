package model

import "errors"

type Currency struct {
	ID              int64  `json:"id"`
	Code            string `json:"code"`
	Name            string `json:"name"`
	MinorUnitDigits int    `json:"minor_unit_digits"`
	IsActive        bool   `json:"is_active"`
}

var (
	ErrCurrencyNotFound  = errors.New("currency not found")
	ErrCurrencyNotActive = errors.New("currency is not active")
)
