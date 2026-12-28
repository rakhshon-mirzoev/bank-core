package model

import (
	"errors"
	"time"
)

var (
	ErrINNTaken         = errors.New("inn already registered")
	ErrPhoneTaken       = errors.New("phone number already registered")
	ErrCustomerNotFound = errors.New("customer not found")
)

const (
	StatusActive  = "active"
	StatusBlocked = "blocked"
)

type Customer struct {
	ID          int64     `json:"id"`
	FirstName   string    `json:"first_name"`
	LastName    string    `json:"last_name"`
	INN         string    `json:"inn"`
	PhoneNumber string    `json:"phone_number"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}
