package models

import "time"

type AccountUser struct {
	ID          string
	Email       string
	DisplayName string
	Role        string
	UserType    string
	Status      string
}

type AccountSession struct {
	ID          int64
	TokenHash   string
	AccountID   string
	Email       string
	DisplayName string
	Role        string
	UserType    string
	ExpiresAt   time.Time
	CreatedAt   time.Time
	LastSeenAt  time.Time
	IP          string
	UserAgent   string
}
