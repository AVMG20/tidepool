// Package projecttests runs the tests of all of a project's functions.
package projecttests

import (
	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/functions"
	"app/services"
)

func Store(r *web.Request) *web.Response {
	project := access.From(r).Project
	fns, err := functions.List(r, project)
	if err != nil {
		return apierr.Response(err)
	}

	reports, err := services.From(r).Functions.RunTests(r, project, fns, "")
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(reports)
}
