// Package projectlogs is a project's activity log: failed API requests,
// function and job runs, and webhook deliveries, newest first.
package projectlogs

import (
	"strconv"

	"go.laravel.com/web"

	"app/access"
	"app/activity"
	"app/apierr"
)

func Index(r *web.Request) *web.Response {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))

	entries, err := activity.List(r, access.From(r).Project, activity.Filter{
		Source: q.Get("source"),
		Level:  q.Get("level"),
		Limit:  limit,
		Before: q.Get("before"),
	})
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(entries)
}
