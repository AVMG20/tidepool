// Package authuser returns the end user an access token belongs to, at
// /auth/v1/{ref}/user, and lets them change their password.
package authuser

import (
	"net/http"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/endusers"
	"app/models"
	"app/projects"
)

func Show(r *web.Request) *web.Response {
	p := access.From(r)
	if p.EndUser == nil || p.EndUser.Role == models.RoleService {
		return unauthorized()
	}
	db, err := projects.DB(r, p.Project)
	if err != nil {
		return apierr.Response(err)
	}

	user, err := endusers.Find(r, db, p.EndUser.ID)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(user)
}

type passwordChange struct {
	Password        string `json:"password"`
	CurrentPassword string `json:"current_password"`
}

// Update changes the user's password. That ends all of their sessions, so it
// answers with a new session for the device that made the change.
func Update(r *web.Request) *web.Response {
	p := access.From(r)
	if p.EndUser == nil || p.EndUser.Role == models.RoleService {
		return unauthorized()
	}
	in, res := apierr.Decode[passwordChange](r)
	if res != nil {
		return res
	}
	if in.Password == "" {
		return access.Deny(http.StatusBadRequest, "send {\"password\": \"new\", \"current_password\": \"old\"}")
	}
	db, err := projects.DB(r, p.Project)
	if err != nil {
		return apierr.Response(err)
	}

	if err := endusers.ChangePassword(r, db, p.EndUser.ID, in.CurrentPassword, in.Password); err != nil {
		return apierr.Response(err)
	}
	user, err := endusers.Find(r, db, p.EndUser.ID)
	if err != nil {
		return apierr.Response(err)
	}
	session, err := endusers.StartSession(r, db, p.Project, user, r.UserAgent())
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(session)
}

func unauthorized() *web.Response {
	return access.Deny(http.StatusUnauthorized, "send an end user's access token as Authorization: Bearer <jwt>")
}
