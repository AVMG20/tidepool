// Package docpages serves the public documentation site.
package docpages

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

func Show(r *web.Request) *web.Response {
	return inertia.Render("Docs/Show", inertia.Props{"page": r.PathValue("page")})
}
