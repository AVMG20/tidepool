// Package authuser is the signed-in end user at /auth/v1/{ref}/user: their
// account and profile, which they update, and their password.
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
	if err == nil {
		user, err = endusers.ForClient(r, db, user)
	}
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(user)
}

type change struct {
	Data            map[string]any `json:"data"`
	Password        string         `json:"password"`
	CurrentPassword string         `json:"current_password"`
}

// Update changes the user's profile (data, with the same checks as a REST
// update of their users row) and/or their password. A new password ends
// all of their sessions, so it answers with a new session for the device
// that made the change; otherwise it answers with the user.
func Update(r *web.Request) *web.Response {
	p := access.From(r)
	if p.EndUser == nil || p.EndUser.Role == models.RoleService {
		return unauthorized()
	}
	in, res := apierr.Decode[change](r)
	if res != nil {
		return res
	}
	if in.Password == "" && in.Data == nil {
		return access.Deny(http.StatusBadRequest, `send {"data": {"name": "..."}} to update the profile, or {"password": "new", "current_password": "old"} to change the password`)
	}
	db, err := projects.DB(r, p.Project)
	if err != nil {
		return apierr.Response(err)
	}

	if in.Password != "" {
		if err := endusers.CheckPasswordChange(r, db, p.EndUser.ID, in.CurrentPassword, in.Password); err != nil {
			return apierr.Response(err)
		}
	}
	user, err := endusers.UpdateProfile(r, db, p.EndUser.ID, in.Data, p.Actor("auth"))
	if err != nil {
		return apierr.Response(err)
	}
	if in.Password == "" {
		user, err = endusers.ForClient(r, db, user)
		if err != nil {
			return apierr.Response(err)
		}
		return web.JSON(user)
	}

	if err := endusers.ChangePassword(r, db, p.EndUser.ID, in.CurrentPassword, in.Password); err != nil {
		return apierr.Response(err)
	}
	user, err = endusers.Find(r, db, p.EndUser.ID)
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
