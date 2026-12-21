// Package authproviders turns the owner's OAuth connections on and off for
// a project, at /api/v1/projects/{ref}/auth/providers.
package authproviders

import (
	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/oauth"
)

// Index lists the owner's OAuth connections with whether the project
// offers each, and the callback URL they share.
func Index(r *web.Request) *web.Response {
	providers, err := oauth.Providers(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}
	return web.JSON(map[string]any{"providers": providers, "callback_url": oauth.CallbackURL(r)})
}

type toggle struct {
	Enabled *bool `json:"enabled"`
}

// Update enables or disables a provider by its slug.
func Update(r *web.Request) *web.Response {
	in, res := apierr.Decode[toggle](r)
	if res != nil {
		return res
	}
	if in.Enabled == nil {
		return access.Deny(400, `send {"enabled": true} or {"enabled": false}`)
	}
	provider, err := oauth.SetEnabled(r, access.From(r).Project, r.PathValue("slug"), *in.Enabled)
	if err != nil {
		return apierr.Response(err)
	}
	return web.JSON(provider)
}
