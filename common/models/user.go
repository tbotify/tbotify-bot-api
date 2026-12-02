package models

import (
	"time"
)

type User struct {
	ID         int64     `json:"id" db:"id"`
	Role       UserRole  `json:"role" db:"role"`
	TelegramId string    `json:"telegram_id" db:"telegram_id" validate:"required,max=16"`
	CreatedAt  time.Time `json:"created_at" db:"created_at"`
	UpdatedAt  time.Time `json:"updated_at" db:"updated_at"`
}

type UserRole string

const (
	ROLE_USER    UserRole = "ROLE_USER"
	ROLE_MANAGER UserRole = "ROLE_MANAGER"
	ROLE_ADMIN   UserRole = "ROLE_ADMIN"
)
