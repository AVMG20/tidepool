// Package authproviders manages the OAuth providers a project's end users
// can sign in with, at /api/v1/projects/{ref}/auth/providers. Client secrets
// are write-only.
package authproviders

import (
	"encoding/json"
	"io"
	"net/http"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/oauth"
)

// Index lists the providers and the callback URL to register with them.
func Index(r *web.Request) *web.Response {
	providers, err := oauth.Providers(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}
	return web.JSON(map[string]any{"providers": providers, "callback_url": oauth.CallbackURL(r)})
}

func Store(r *web.Request) *web.Response {
	in, res := apierr.Decode[oauth.ProviderInput](r)
	if res != nil {
		return res
	}
	provider, err := oauth.CreateProvider(r, access.From(r).Project, in)
	if err != nil {
		return apierr.Response(err)
	}
	return web.Created(provider)
}

// Update changes only the fields the body sends.
func Update(r *web.Request) *web.Response {
	provider, err := oauth.FindProvider(r, access.From(r).Project, r.PathValue("slug"))
	if err != nil {
		return apierr.Response(err)
	}
	in := oauth.InputOf(provider)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return access.Deny(http.StatusBadRequest, "could not read the request body")
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return access.Deny(http.StatusBadRequest, "invalid JSON body: "+err.Error())
	}
	if err := oauth.UpdateProvider(r, &provider, in); err != nil {
		return apierr.Response(err)
	}
	return web.JSON(provider)
}

func Destroy(r *web.Request) *web.Response {
	provider, err := oauth.FindProvider(r, access.From(r).Project, r.PathValue("slug"))
	if err != nil {
		return apierr.Response(err)
	}
	if err := oauth.DeleteProvider(r, &provider); err != nil {
		return apierr.Response(err)
	}
	return web.NoContent()
}
