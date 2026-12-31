package model

import (
	"encoding/json"
	"errors"
)

var ErrUnavailable = errors.New("outbox: destination is unavailable")

type Message struct {
	ID         int64
	EventType  string
	Payload    json.RawMessage
	Attempts   int
	MessageKey string
}
