// Package projectbackups lists, makes and deletes a project's database
// backups.
package projectbackups

import (
	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/projects"
	"app/services"
)

func Index(r *web.Request) *web.Response {
	list, err := services.From(r).Backups.List(access.From(r).Project.Ref)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(list)
}

// Store makes a manual backup.
func Store(r *web.Request) *web.Response {
	b, err := projects.CreateBackup(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}

	return web.Created(b)
}

func Destroy(r *web.Request) *web.Response {
	if err := services.From(r).Backups.Delete(access.From(r).Project.Ref, r.PathValue("id")); err != nil {
		return apierr.Response(err)
	}

	return web.NoContent()
}
