package model

import "encoding/json"

type Message struct {
	ID        int64
	EventType string
	Payload   json.RawMessage
	Attempts  int
}
