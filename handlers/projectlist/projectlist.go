// Package projectlist is the signed-in user's list of projects, where new
// projects are made.
package projectlist

import (
	"errors"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/projects"
	"app/quotas"
	"app/tursodb"
)

type NewProject struct {
	Name string `json:"name"`
}

func (f *NewProject) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Name, rule.Required, rule.Max(64)))
}

func Index(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	list, err := projects.Summaries(r, user)
	if err != nil {
		return web.Fail(err)
	}
	usage, err := quotas.For(r, user)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Projects/Index", inertia.Props{"projects": list, "usage": usage})
}

// Store creates a project and flashes its service key, which is shown once.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[NewProject]()
	if err != nil {
		return web.Fail(err)
	}

	project, _, serviceKey, err := projects.Create(r, models.CurrentUser(r), form.Name)
	if errors.Is(err, quotas.ErrProjects) || errors.Is(err, tursodb.ErrInvalid) {
		return web.Invalid("name", err.Error())
	}
	if err != nil {
		return web.Fail(err)
	}

	r.Session().Flash("token", serviceKey)
	inertia.Flash(r, "token", serviceKey)

	return web.Redirect("/project/" + project.Ref)
}
