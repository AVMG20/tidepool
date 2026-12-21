// Package oauthcallbacks is the callback URL every project's OAuth sign-ins
// share, /auth/v1/oauth/callback. It sends the end user back to the app.
package oauthcallbacks

import (
	"net/http"

	"go.laravel.com/web"

	"app/apierr"
	"app/oauth"
)

func Show(r *web.Request) *web.Response {
	to, err := oauth.Callback(r, r.URL.Query(), r.UserAgent())
	if err != nil {
		return apierr.New(http.StatusBadRequest, "invalid_state", err.Error())
	}
	return web.Redirect(to)
}
