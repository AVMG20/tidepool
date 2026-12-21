// Package authuser returns the end user an access token belongs to, at
// /auth/v1/{ref}/user.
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
		return access.Deny(http.StatusUnauthorized, "send an end user's access token as Authorization: Bearer <jwt>")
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
