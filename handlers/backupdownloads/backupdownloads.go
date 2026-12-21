// Package backupdownloads serves a stored backup as a SQLite file.
package backupdownloads

import (
	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/services"
)

func Show(r *web.Request) *web.Response {
	ref := access.From(r).Project.Ref
	path, b, err := services.From(r).Backups.File(ref, r.PathValue("id"))
	if err != nil {
		return apierr.Response(err)
	}

	return web.Download(path, b.Filename(ref)).WithHeader("Content-Type", "application/vnd.sqlite3")
}
