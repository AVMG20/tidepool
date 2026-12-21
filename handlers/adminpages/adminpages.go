// Package adminpages is the install's admin page.
package adminpages

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/admin"
)

func Index(r *web.Request) *web.Response {
	users, err := admin.Users(r)
	if err != nil {
		return web.Fail(err)
	}
	invites, err := admin.Invites(r)
	if err != nil {
		return web.Fail(err)
	}
	views := make([]admin.InviteView, len(invites))
	for i, inv := range invites {
		views[i] = admin.ViewInvite(r, inv)
	}

	return inertia.Render("Admin/Index", inertia.Props{
		"settings": map[string]any{"registration": admin.Registration(r)},
		"users":    users,
		"invites":  views,
	})
}
