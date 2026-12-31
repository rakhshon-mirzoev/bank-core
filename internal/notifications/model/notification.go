package model

import (
	"encoding/json"
	"errors"
	"time"
)

var (
	ErrBadEvent = errors.New("notifications: bad event")
	ErrNotFound = errors.New("notifications: not found")
)

type Event struct {
	MessageID int64
	Type      string
	Payload   json.RawMessage
}

type Notification struct {
	ID         int64           `json:"id"`
	CustomerID int64           `json:"-"`
	MessageID  int64           `json:"-"`
	Type       string          `json:"type"`
	Data       json.RawMessage `json:"data"`
	CreatedAt  time.Time       `json:"created_at"`
	ReadAt     *time.Time      `json:"read_at"`
}

type Page struct {
	Items      []Notification `json:"items"`
	NextCursor *int64         `json:"next_cursor,omitempty"`
}
