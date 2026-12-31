package model

import (
	"encoding/json"
	"errors"
)

var ErrBadEvent = errors.New("notifications: bad event")

type Event struct {
	MessageID int64
	Type      string
	Payload   json.RawMessage
}

type Notification struct {
	CustomerID int64
	MessageID  int64
	Type       string
	Data       json.RawMessage
}
