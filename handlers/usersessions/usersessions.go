// Package usersessions lets admins sign an end user out of every device.
package usersessions

import (
	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/endusers"
	"app/projects"
)

// Destroy ends all of the user's sessions. Their access tokens stay valid
// until they expire, at most an hour later.
func Destroy(r *web.Request) *web.Response {
	db, err := projects.DB(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}
	user, err := endusers.Find(r, db, r.PathValue("id"))
	if err != nil {
		return apierr.Response(err)
	}
	n, err := endusers.SignOutEverywhere(r, db, user.ID, "")
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(map[string]any{"revoked": n})
}
