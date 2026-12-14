package model

import (
	"errors"
	"time"
)

var (
	ErrInvalidCredentials   = errors.New("invalid email or password")
	ErrUserBlocked          = errors.New("user is blocked")
	ErrInvalidRefreshToken  = errors.New("invalid refresh token")
	ErrRefreshTokenNotFound = errors.New("refresh token not found")
)

type RefreshToken struct {
	ID        int64
	UserID    int64
	FamilyID  string
	ExpiresAt time.Time
	RevokedAt *time.Time
}

type Tokens struct {
	AccessToken      string
	AccessExpiresAt  time.Time
	RefreshToken     string
	RefreshExpiresAt time.Time
}
