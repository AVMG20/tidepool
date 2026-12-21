// Package admin is the install's administration: who the admins are
// (TIDEPOOL_ADMIN_EMAILS), install-wide settings such as the registration
// mode, invites, and the users with their quotas.
package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/projects"
	"app/quotas"
	"app/services"
)

// Is reports whether user is an admin of this install.
func Is(ctx context.Context, user *models.User) bool {
	return user != nil && slices.ContainsFunc(services.From(ctx).Admins, func(email string) bool {
		return strings.EqualFold(email, user.Email)
	})
}

// IsEmail reports whether email belongs to an admin.
func IsEmail(ctx context.Context, email string) bool {
	return Is(ctx, &models.User{Email: email})
}

// Only lets admins through and answers everyone else with a 403.
type Only struct{}

func (Only) Handle(r *web.Request, next web.Next) *web.Response {
	if !Is(r, models.CurrentUser(r)) {
		return web.Abort(http.StatusForbidden)
	}
	return next(r)
}

// Registration is the current registration mode: open, invite or closed.
func Registration(ctx context.Context) string {
	s, err := model.Query[models.Setting]().WhereEq("key", "registration").First(ctx)
	if err != nil || !slices.Contains(models.RegistrationModes, s.Value) {
		return models.RegistrationInvite
	}
	return s.Value
}

// SetRegistration changes the registration mode.
func SetRegistration(ctx context.Context, mode string) error {
	if !slices.Contains(models.RegistrationModes, mode) {
		return fmt.Errorf("registration must be one of %s", strings.Join(models.RegistrationModes, ", "))
	}
	s, err := model.Query[models.Setting]().WhereEq("key", "registration").First(ctx)
	if err != nil {
		return model.Create(ctx, &models.Setting{Key: "registration", Value: mode})
	}
	s.Value = mode
	return model.Save(ctx, &s)
}

// NewInvite describes an invite to create.
type NewInvite struct {
	Email         *string `json:"email"`
	MaxUses       *int64  `json:"max_uses"`
	ExpiresInDays *int    `json:"expires_in_days"`
}

// CreateInvite makes an invite link.
func CreateInvite(ctx context.Context, by *models.User, in NewInvite) (models.Invite, error) {
	inv := models.Invite{Token: models.NewInviteToken(), MaxUses: in.MaxUses, CreatedBy: &by.ID}
	if in.Email != nil && strings.TrimSpace(*in.Email) != "" {
		email := strings.ToLower(strings.TrimSpace(*in.Email))
		inv.Email = &email
	}
	if in.ExpiresInDays != nil && *in.ExpiresInDays > 0 {
		at := date.Now(ctx).Add(time.Duration(*in.ExpiresInDays) * 24 * time.Hour)
		inv.ExpiresAt = &at
	}
	return inv, model.Create(ctx, &inv)
}

// Invites lists every invite, newest first.
func Invites(ctx context.Context) ([]models.Invite, error) {
	return model.Query[models.Invite]().OrderByDesc("id").Get(ctx)
}

// InviteURL is the registration link of an invite.
func InviteURL(ctx context.Context, inv models.Invite) string {
	return strings.TrimRight(config.From(ctx).App.URL, "/") + "/register?invite=" + inv.Token
}

// ErrInvite means an invite is missing, used up, expired, or for someone else.
var ErrInvite = errors.New("this invite link is not valid")

// Invite finds the invite with token if it still admits email ("" admits
// any address on an unlocked invite).
func Invite(ctx context.Context, token, email string) (models.Invite, error) {
	if token == "" {
		return models.Invite{}, ErrInvite
	}
	inv, err := model.Query[models.Invite]().WhereEq("token", token).First(ctx)
	if err != nil {
		return inv, ErrInvite
	}
	check := email
	if check == "" && inv.Email != nil {
		check = *inv.Email
	}
	if !inv.Admits(check, date.Now(ctx)) {
		return inv, ErrInvite
	}
	return inv, nil
}

// Redeem counts one use of an invite, unless its last one was just taken.
func Redeem(ctx context.Context, inv *models.Invite) error {
	n, err := model.Query[models.Invite]().WhereEq("id", inv.ID).
		WhereRaw("(max_uses is null or uses < max_uses)").
		Update(ctx, db.Values{"uses": db.Raw("uses + 1")})
	if err == nil && n == 0 {
		return ErrInvite
	}
	return err
}

// CanRegister reports whether email may register now, given the mode and
// an optional invite token. Admins always may.
func CanRegister(ctx context.Context, email, token string) (*models.Invite, error) {
	if IsEmail(ctx, email) {
		return nil, nil
	}
	switch Registration(ctx) {
	case models.RegistrationOpen:
		return nil, nil
	case models.RegistrationClosed:
		return nil, errors.New("registration is closed")
	}
	inv, err := Invite(ctx, token, email)
	if err != nil {
		return nil, errors.New("registration is by invite only: " + ErrInvite.Error())
	}
	return &inv, nil
}

// UserSummary is a user as the admin page lists them.
type UserSummary struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Email       string    `json:"email"`
	IsAdmin     bool      `json:"is_admin"`
	Projects    int       `json:"projects"`
	UsageBytes  int64     `json:"usage_bytes"`
	QuotaBytes  int64     `json:"quota_bytes"`
	MaxProjects int       `json:"max_projects"`
	CreatedAt   time.Time `json:"created_at"`
}

// Users lists every user with their usage and limits.
func Users(ctx context.Context) ([]UserSummary, error) {
	users, err := model.Query[models.User]().OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]UserSummary, len(users))
	for i := range users {
		if out[i], err = Summary(ctx, &users[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func Summary(ctx context.Context, u *models.User) (UserSummary, error) {
	usage, err := quotas.For(ctx, u)
	return UserSummary{
		ID: u.ID, Name: u.Name, Email: u.Email, IsAdmin: Is(ctx, u),
		Projects: usage.Projects, UsageBytes: usage.Bytes, QuotaBytes: usage.QuotaBytes, MaxProjects: usage.MaxProjects,
		CreatedAt: u.CreatedAt,
	}, err
}

// DeleteUser removes a user with all of their projects.
func DeleteUser(ctx context.Context, user *models.User) error {
	list, err := projects.List(ctx, user)
	if err != nil {
		return err
	}
	for i := range list {
		if err := projects.Delete(ctx, &list[i]); err != nil {
			return err
		}
	}
	return model.Delete(ctx, user)
}

// InviteView is an invite as the admin page shows it, with its link.
type InviteView struct {
	ID        int64      `json:"id"`
	Token     string     `json:"token"`
	URL       string     `json:"url"`
	Email     *string    `json:"email"`
	Uses      int64      `json:"uses"`
	MaxUses   *int64     `json:"max_uses"`
	ExpiresAt *time.Time `json:"expires_at"`
	CreatedAt time.Time  `json:"created_at"`
}

func ViewInvite(ctx context.Context, inv models.Invite) InviteView {
	return InviteView{
		ID: inv.ID, Token: inv.Token, URL: InviteURL(ctx, inv), Email: inv.Email,
		Uses: inv.Uses, MaxUses: inv.MaxUses, ExpiresAt: inv.ExpiresAt, CreatedAt: inv.CreatedAt,
	}
}
