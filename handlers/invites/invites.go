// Package invites lets admins hand out registration links.
package invites

import (
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/admin"
	"app/models"
)

type NewInvite struct {
	Email         *string `json:"email" transform:"lowercase"`
	MaxUses       *int64  `json:"max_uses"`
	ExpiresInDays *int    `json:"expires_in_days"`
}

func (f *NewInvite) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Email, rule.Max(255)),
		rule.Field(&f.MaxUses, rule.Min(1)),
		rule.Field(&f.ExpiresInDays, rule.Min(1), rule.Max(3650)),
	)
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[NewInvite]()
	if err != nil {
		return web.Fail(err)
	}

	inv, err := admin.CreateInvite(r, models.CurrentUser(r), admin.NewInvite{Email: form.Email, MaxUses: form.MaxUses, ExpiresInDays: form.ExpiresInDays})
	if err != nil {
		return web.Fail(err)
	}

	return web.Created(admin.ViewInvite(r, inv))
}

func Destroy(r *web.Request) *web.Response {
	id, err := r.PathInt("id")
	if err != nil {
		return web.Fail(err)
	}
	inv, err := model.Find[models.Invite](r, id)
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Delete(r, &inv); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
