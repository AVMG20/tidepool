// Package authtokens signs end users in with a password at
// /auth/v1/{ref}/token.
package authtokens

import (
	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/endusers"
	"app/projects"
)

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func Store(r *web.Request) *web.Response {
	in, res := apierr.Decode[credentials](r)
	if res != nil {
		return res
	}
	project := access.From(r).Project
	db, err := projects.DB(r, project)
	if err != nil {
		return apierr.Response(err)
	}

	user, err := endusers.Authenticate(r, db, in.Email, in.Password)
	if err != nil {
		return apierr.Response(err)
	}
	session, err := endusers.Issue(project, user)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(session)
}
