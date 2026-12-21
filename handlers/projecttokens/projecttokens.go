// Package projecttokens manages a project's API keys.
package projecttokens

import (
	"net/http"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/projects"
)

func Index(r *web.Request) *web.Response {
	p := access.From(r)
	if !projects.CanManage(p) {
		return denied()
	}
	tokens, err := projects.Tokens(r, p.Project)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(tokens)
}

// Store creates a token and returns its secret, which is never shown again.
func Store(r *web.Request) *web.Response {
	p := access.From(r)
	if !projects.CanManage(p) {
		return denied()
	}
	in, res := apierr.Decode[projects.NewToken](r)
	if res != nil {
		return res
	}

	token, secret, err := projects.CreateToken(r, p.Project, in)
	if err != nil {
		return apierr.Response(err)
	}

	return web.Created(map[string]any{"token": token, "secret": secret})
}

func Destroy(r *web.Request) *web.Response {
	p := access.From(r)
	if !projects.CanManage(p) {
		return denied()
	}
	id, err := r.PathInt("id")
	if err != nil {
		return access.Deny(http.StatusNotFound, "token not found")
	}

	if err := projects.DeleteToken(r, p.Project, id); err != nil {
		return apierr.Response(err)
	}

	return web.NoContent()
}

func denied() *web.Response {
	return access.Deny(http.StatusForbidden, "only the dashboard or an account token can manage project tokens")
}
