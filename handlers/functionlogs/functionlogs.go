// Package functionlogs lists a function's invocations and log lines.
package functionlogs

import (
	"strconv"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/functions"
)

func Index(r *web.Request) *web.Response {
	fn, err := functions.Find(r, access.From(r).Project, r.PathValue("slug"))
	if err != nil {
		return apierr.Response(err)
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))

	logs, err := functions.Logs(r, fn, limit)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(logs)
}
