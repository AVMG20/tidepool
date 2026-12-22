// Package projectfunctions is the management API's function resource.
package projectfunctions

import (
	"errors"
	"net/http"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/functions"
	"app/services"
)

func Index(r *web.Request) *web.Response {
	fns, err := functions.List(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(fns)
}

func Store(r *web.Request) *web.Response {
	in, res := apierr.Decode[functions.Input](r)
	if res != nil {
		return res
	}

	fn, err := services.From(r).Functions.Create(r, access.From(r).Project, in)
	if err != nil {
		return fail(err)
	}

	return web.Created(fn)
}

func Show(r *web.Request) *web.Response {
	fn, err := functions.Find(r, access.From(r).Project, r.PathValue("slug"))
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(fn)
}

func Update(r *web.Request) *web.Response {
	project := access.From(r).Project
	fn, err := functions.Find(r, project, r.PathValue("slug"))
	if err != nil {
		return apierr.Response(err)
	}
	in, res := apierr.Decode[functions.Input](r)
	if res != nil {
		return res
	}

	fn, err = services.From(r).Functions.Update(r, project, fn, in)
	if err != nil {
		return fail(err)
	}

	return web.JSON(fn)
}

func Destroy(r *web.Request) *web.Response {
	project := access.From(r).Project
	fn, err := functions.Find(r, project, r.PathValue("slug"))
	if err != nil {
		return apierr.Response(err)
	}

	if err := services.From(r).Functions.Delete(r, project, fn); err != nil {
		return apierr.Response(err)
	}

	return web.NoContent()
}

func fail(err error) *web.Response {
	if errors.Is(err, functions.ErrConflict) {
		return access.Deny(http.StatusConflict, err.Error())
	}
	var failed *functions.TestsFailedError
	if errors.As(err, &failed) {
		body := map[string]any{"code": "tests_failed", "message": failed.Error(), "report": failed.Report}
		return web.JSON(map[string]any{"error": body}).WithStatus(http.StatusUnprocessableEntity)
	}
	return apierr.Response(err)
}
