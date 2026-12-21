// Package projectschedules lists every cron schedule in a project.
package projectschedules

import (
	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/functions"
)

func Index(r *web.Request) *web.Response {
	schedules, err := functions.Schedules(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(schedules)
}
