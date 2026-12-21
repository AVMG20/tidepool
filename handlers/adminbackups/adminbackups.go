// Package adminbackups changes the install's automatic backup schedule.
package adminbackups

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/projects"
)

type Settings struct {
	Enabled   bool `json:"enabled"`
	Retention int  `json:"retention"`
}

func (f *Settings) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Retention, rule.Required, rule.Min(1), rule.Max(projects.MaxRetention)))
}

func Update(r *web.Request) *web.Response {
	form, err := r.Validate[Settings]()
	if err != nil {
		return web.Fail(err)
	}

	if err := projects.SetAutoBackups(r, projects.BackupSettings{Enabled: form.Enabled, Retention: form.Retention}); err != nil {
		return web.Fail(err)
	}

	return web.JSON(projects.AutoBackups(r))
}
