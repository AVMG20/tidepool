// Package authredirects manages where a project's OAuth sign-ins may send
// end users back to, at /api/v1/projects/{ref}/auth/redirect-urls.
package authredirects

import (
	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/oauth"
)

func Show(r *web.Request) *web.Response {
	settings, err := oauth.Redirects(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}
	return web.JSON(settings)
}

func Update(r *web.Request) *web.Response {
	in, res := apierr.Decode[oauth.RedirectSettings](r)
	if res != nil {
		return res
	}
	settings, err := oauth.SetRedirects(r, access.From(r).Project, in)
	if err != nil {
		return apierr.Response(err)
	}
	return web.JSON(settings)
}
