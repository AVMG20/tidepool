// Package functioninvocations runs a function once as a test, from the
// dashboard or an agent.
package functioninvocations

import (
	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/functions"
	"app/services"
)

func Store(r *web.Request) *web.Response {
	p := access.From(r)
	fn, err := functions.Find(r, p.Project, r.PathValue("slug"))
	if err != nil {
		return apierr.Response(err)
	}
	in, res := apierr.Decode[functions.TestInput](r)
	if res != nil {
		return res
	}

	out, err := services.From(r).Functions.Test(r, p.Project, fn, in, functions.UserOf(p))
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(out)
}
