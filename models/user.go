package models

import (
	"context"
	"strconv"
	"time"

	"go.laravel.com/auth"
)

type User struct {
	ID              int64      `json:"id"`
	Name            string     `json:"name"`
	Email           string     `json:"email"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
	Password        string     `json:"-"`
	RememberToken   *string    `json:"-"`
	QuotaBytes      *int64     `json:"quota_bytes"`
	MaxProjects     *int64     `json:"max_projects"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

var _ auth.Authenticatable = User{}

func (u User) AuthIdentifier() string {
	return strconv.FormatInt(u.ID, 10)
}

func (u User) AuthPassword() string {
	return u.Password
}

func (u User) AuthRememberToken() string {
	if u.RememberToken == nil {
		return ""
	}

	return *u.RememberToken
}

// CurrentUser returns the signed-in dashboard user, or nil for guests and on
// routes without session authentication (the API and the public surfaces).
func CurrentUser(ctx context.Context) *User {
	if auth.ID(ctx) == "" {
		return nil
	}
	return auth.User[User](ctx)
}
