// Package projectusers lets admins manage a project's end users.
package projectusers

import (
	"strconv"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/endusers"
	"app/projects"
)

func Index(r *web.Request) *web.Response {
	db, err := projects.DB(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))

	users, err := endusers.List(r, db, limit, offset)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(users)
}

func Store(r *web.Request) *web.Response {
	in, res := apierr.Decode[endusers.NewUser](r)
	if res != nil {
		return res
	}
	db, err := projects.DB(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}

	user, err := endusers.Create(r, db, in)
	if err != nil {
		return apierr.Response(err)
	}

	return web.Created(user)
}

func Destroy(r *web.Request) *web.Response {
	db, err := projects.DB(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}
	if err := endusers.Delete(r, db, r.PathValue("id")); err != nil {
		return apierr.Response(err)
	}

	return web.NoContent()
}
