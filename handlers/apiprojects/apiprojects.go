// Package apiprojects is the management API's project resource.
package apiprojects

import (
	"net/http"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/models"
	"app/projects"
)

type projectInput struct {
	Name string `json:"name"`
}

func Index(r *web.Request) *web.Response {
	list, err := projects.List(r, access.From(r).User)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(list)
}

func Store(r *web.Request) *web.Response {
	in, res := apierr.Decode[projectInput](r)
	if res != nil {
		return res
	}

	project, anon, service, err := projects.Create(r, access.From(r).User, in.Name)
	if err != nil {
		return apierr.Response(err)
	}

	return web.Created(map[string]any{"project": project, "anon_key": anon, "service_key": service})
}

func Show(r *web.Request) *web.Response {
	project := access.From(r).Project
	if access.From(r).Role() == models.RoleAnon {
		return web.JSON(map[string]any{"project": project})
	}
	stats, err := projects.ProjectStats(r, project)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(map[string]any{"project": project, "stats": stats})
}

func Update(r *web.Request) *web.Response {
	p := access.From(r)
	if !projects.CanManage(p) {
		return access.Deny(http.StatusForbidden, "project tokens cannot rename the project")
	}
	in, res := apierr.Decode[projectInput](r)
	if res != nil {
		return res
	}

	if err := projects.Rename(r, p.Project, in.Name); err != nil {
		return apierr.Response(err)
	}

	return web.JSON(p.Project)
}

func Destroy(r *web.Request) *web.Response {
	p := access.From(r)
	if !projects.CanManage(p) || !p.Can(models.ScopeProjectsDelete) {
		return access.Deny(http.StatusForbidden, "deleting a project needs the projects:delete scope")
	}

	if err := projects.Delete(r, p.Project); err != nil {
		return apierr.Response(err)
	}

	return web.NoContent()
}
