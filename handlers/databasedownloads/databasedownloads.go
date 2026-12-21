// Package databasedownloads serves a consistent snapshot of a project's
// live database as a standard SQLite file.
package databasedownloads

import (
	"time"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/backups"
	"app/services"
)

func Show(r *web.Request) *web.Response {
	ref := access.From(r).Project.Ref
	path, cleanup, err := services.From(r).Backups.Download(r, ref)
	if err != nil {
		return apierr.Response(err)
	}
	r.AfterResponse(cleanup)

	return web.Download(path, backups.Filename(ref, time.Now())).WithHeader("Content-Type", "application/vnd.sqlite3")
}
