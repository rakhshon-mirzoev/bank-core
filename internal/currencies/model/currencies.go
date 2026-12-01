package model

type Currency struct {
	ID              int64  `json:"id"`
	Code            string `json:"code"`
	Name            string `json:"name"`
	MinorUnitDigits int    `json:"minor_unit_digits"`
	IsActive        bool   `json:"is_active"`
}
