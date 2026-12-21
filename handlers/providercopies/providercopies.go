// Package providercopies copies an OAuth provider from one of the signed-in
// user's projects to another. Only the dashboard can: a project's keys give
// no access to other projects.
package providercopies

import (
	"errors"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/access"
	"app/models"
	"app/oauth"
	"app/projects"
	"app/tursodb"
)

type CopyForm struct {
	From     string `json:"from"`
	Provider string `json:"provider"`
}

func (f *CopyForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.From, rule.Required),
		rule.Field(&f.Provider, rule.Required),
	)
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[CopyForm]()
	if err != nil {
		return web.Fail(err)
	}
	to := access.From(r).Project
	from, err := projects.Find(r, models.CurrentUser(r), form.From)
	if err != nil {
		return web.Abort(404)
	}
	provider, err := oauth.FindProvider(r, &from, form.Provider)
	if err != nil {
		return web.Abort(404)
	}
	err = oauth.CopyProvider(r, provider, to)
	if errors.Is(err, tursodb.ErrInvalid) {
		return web.Invalid("provider", to.Name+" already has a provider with slug "+provider.Slug+".")
	}
	if err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "status", "Copied "+provider.Name+" to "+to.Name+".")
	return web.Back()
}
