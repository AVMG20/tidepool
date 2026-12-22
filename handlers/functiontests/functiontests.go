// Package functiontests runs a function's tests.
package functiontests

import (
	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/functions"
	"app/services"
)

// Store runs the tests with the changes in the body applied, unsaved; {}
// tests the function as it is.
func Store(r *web.Request) *web.Response {
	project := access.From(r).Project
	fn, err := functions.Find(r, project, r.PathValue("slug"))
	if err != nil {
		return apierr.Response(err)
	}
	in, res := apierr.Decode[functions.Input](r)
	if res != nil {
		return res
	}

	report, err := services.From(r).Functions.TestDraft(r, project, fn, in)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(report)
}
