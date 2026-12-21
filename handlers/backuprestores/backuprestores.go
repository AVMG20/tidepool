// Package backuprestores replaces a project's database with one of its
// backups.
package backuprestores

import (
	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/projects"
)

// Store restores the backup. The current database is backed up first; the
// response names that backup, so the restore can be undone.
func Store(r *web.Request) *web.Response {
	p := access.From(r)
	id := r.PathValue("id")
	safety, err := projects.RestoreBackup(r, p.Project, id, "dashboard")
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(map[string]any{"restored": id, "safety_backup": safety})
}
