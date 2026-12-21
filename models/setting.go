package models

import (
	"time"

	"go.laravel.com/model"
)

// Setting is an install-wide setting an admin can change, such as
// "registration".
type Setting struct {
	model.Model

	ID        int64     `json:"id"`
	Key       string    `json:"key"`
	Value     string    `json:"value"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Registration modes: anyone may register, only with an invite, or nobody
// (admins always may).
const (
	RegistrationOpen   = "open"
	RegistrationInvite = "invite"
	RegistrationClosed = "closed"
)

var RegistrationModes = []string{RegistrationOpen, RegistrationInvite, RegistrationClosed}
