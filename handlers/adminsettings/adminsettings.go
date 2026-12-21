// Package adminsettings changes install-wide settings.
package adminsettings

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/admin"
	"app/models"
)

type Settings struct {
	Registration string `json:"registration"`
}

func (f *Settings) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Registration, rule.Required, rule.In(models.RegistrationModes...)))
}

func Update(r *web.Request) *web.Response {
	form, err := r.Validate[Settings]()
	if err != nil {
		return web.Fail(err)
	}

	if err := admin.SetRegistration(r, form.Registration); err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"registration": admin.Registration(r)})
}
