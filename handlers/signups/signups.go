// Package signups registers a project's end users at /auth/v1/{ref}/signup.
package signups

import (
	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/endusers"
	"app/projects"
	"app/quotas"
)

// Store creates the user, with their profile row from the data they send,
// and signs them in.
func Store(r *web.Request) *web.Response {
	in, res := apierr.Decode[endusers.NewUser](r)
	if res != nil {
		return res
	}
	project := access.From(r).Project
	db, err := projects.DB(r, project)
	if err != nil {
		return apierr.Response(err)
	}
	if err := quotas.CheckStorage(r, project); err != nil {
		return apierr.Response(err)
	}

	user, err := endusers.SignUp(r, db, in)
	if err != nil {
		return apierr.Response(err)
	}
	session, err := endusers.StartSession(r, db, project, user, r.UserAgent())
	if err != nil {
		return apierr.Response(err)
	}

	return web.Created(session)
}
