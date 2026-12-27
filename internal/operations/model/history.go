package model

import "time"

type Direction string

const (
	DirectionIn  Direction = "in"
	DirectionOut Direction = "out"
)

type HistoryItem struct {
	ID           int64         `json:"id"`
	Type         OperationType `json:"type"`
	Direction    Direction     `json:"direction"`
	AmountMinor  int64         `json:"amount_minor"`
	CurrencyCode string        `json:"currency_code"`
	Counterparty *string       `json:"counterparty,omitempty"`
	Status       Status        `json:"status"`
	CreatedAt    time.Time     `json:"created_at"`
}

type HistoryPage struct {
	Items      []HistoryItem `json:"items"`
	NextCursor *int64        `json:"next_cursor,omitempty"`
}
