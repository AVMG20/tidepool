// Package oauthauthorizations starts an end user's OAuth sign-in at
// /auth/v1/{ref}/authorize by sending them to the provider.
package oauthauthorizations

import (
	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/oauth"
)

func Show(r *web.Request) *web.Response {
	q := r.URL.Query()
	to, err := oauth.Authorize(r, access.From(r).Project, oauth.AuthorizeRequest{
		Provider:            q.Get("provider"),
		RedirectTo:          q.Get("redirect_to"),
		CodeChallenge:       q.Get("code_challenge"),
		CodeChallengeMethod: q.Get("code_challenge_method"),
		Scopes:              q.Get("scopes"),
	})
	if err != nil {
		return apierr.Response(err)
	}
	return web.Redirect(to)
}
