package models

import (
	"strings"
	"time"

	"go.laravel.com/model"
)

// Invite lets people register while registration is invite-only. Email,
// when set, locks it to one address; MaxUses nil means unlimited.
type Invite struct {
	model.Model

	ID        int64      `json:"id"`
	Token     string     `json:"token"`
	Email     *string    `json:"email"`
	Uses      int64      `json:"uses"`
	MaxUses   *int64     `json:"max_uses"`
	ExpiresAt *time.Time `json:"expires_at"`
	CreatedBy *int64     `json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// Admits reports whether the invite may still register email at now.
func (i Invite) Admits(email string, now time.Time) bool {
	switch {
	case i.ExpiresAt != nil && !now.Before(*i.ExpiresAt):
		return false
	case i.MaxUses != nil && i.Uses >= *i.MaxUses:
		return false
	case i.Email != nil && !strings.EqualFold(*i.Email, email):
		return false
	}
	return true
}

// NewInviteToken returns a random invite token.
func NewInviteToken() string {
	return randomString("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789", 32)
}
