package model

import (
	"errors"
	"net/mail"
	"time"
)

const (
	RoleCustomer = "customer"
	RoleAdmin    = "admin"
)

var (
	ErrEmailTaken      = errors.New("email already taken")
	ErrCustomerHasUser = errors.New("customer already has a user")
	ErrUserNotFound    = errors.New("user not found")

	ErrInvalidEmail    = errors.New("invalid email")
	ErrInvalidPassword = errors.New("password must be 8 to 72 bytes")
)

const (
	StatusActive  = "active"
	StatusBlocked = "blocked"
)

// ValidateEmail ожидает уже обрезанную строку: "a@b.com", без имени и угловых скобок.
func ValidateEmail(email string) error {
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || len(email) > 254 {
		return ErrInvalidEmail
	}
	return nil
}

// ValidatePassword: bcrypt учитывает только первые 72 байта, длиннее — отказ, а не тихая обрезка.
func ValidatePassword(password string) error {
	if len(password) < 8 || len(password) > 72 {
		return ErrInvalidPassword
	}
	return nil
}

type User struct {
	ID           int64
	Email        string
	PasswordHash string `json:"-"`
	Role         string
	Status       string
	CustomerID   *int64
	CreatedAt    time.Time
	UpdatedAt    time.Time
}
