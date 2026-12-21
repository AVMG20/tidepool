// Package projecthooks lists which tables have which hooks.
package projecthooks

import (
	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/functions"
)

func Index(r *web.Request) *web.Response {
	triggers, err := functions.Triggers(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(triggers)
}
