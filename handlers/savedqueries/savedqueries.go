// Package savedqueries keeps a project's named SQL snippets.
package savedqueries

import (
	"errors"
	"net/http"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/projects"
)

func Index(r *web.Request) *web.Response {
	queries, err := projects.SavedQueries(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(queries)
}

func Store(r *web.Request) *web.Response {
	in, res := apierr.Decode[projects.QueryInput](r)
	if res != nil {
		return res
	}
	q, err := projects.SaveQuery(r, access.From(r).Project, in)
	if err != nil {
		return failure(err)
	}

	return web.Created(q)
}

func Update(r *web.Request) *web.Response {
	id, err := r.PathInt("id")
	if err != nil {
		return access.Deny(http.StatusNotFound, "saved query not found")
	}
	in, res := apierr.Decode[projects.QueryInput](r)
	if res != nil {
		return res
	}
	q, err := projects.UpdateQuery(r, access.From(r).Project, int64(id), in)
	if err != nil {
		return failure(err)
	}

	return web.JSON(q)
}

func Destroy(r *web.Request) *web.Response {
	id, err := r.PathInt("id")
	if err != nil {
		return access.Deny(http.StatusNotFound, "saved query not found")
	}
	if err := projects.DeleteQuery(r, access.From(r).Project, int64(id)); err != nil {
		return failure(err)
	}

	return web.NoContent()
}

func failure(err error) *web.Response {
	if errors.Is(err, projects.ErrQueryName) {
		return access.Deny(http.StatusUnprocessableEntity, err.Error())
	}
	return apierr.Response(err)
}
