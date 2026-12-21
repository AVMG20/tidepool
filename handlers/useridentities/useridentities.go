// Package useridentities is the signed-in end user's connected OAuth
// providers at /auth/v1/{ref}/user/identities: connecting one more (so they
// can also sign in with it) and disconnecting one.
package useridentities

import (
	"net/http"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/endusers"
	"app/models"
	"app/oauth"
	"app/projects"
)

type link struct {
	Provider            string `json:"provider"`
	RedirectTo          string `json:"redirect_to"`
	CodeChallenge       string `json:"code_challenge"`
	CodeChallengeMethod string `json:"code_challenge_method"`
	Scopes              string `json:"scopes"`
}

// Store starts connecting a provider: it answers with the provider URL to
// send the user to. They come back to redirect_to with a one-time code,
// like a sign-in, and the provider account is now theirs.
func Store(r *web.Request) *web.Response {
	p := access.From(r)
	if p.EndUser == nil || p.EndUser.Role == models.RoleService {
		return unauthorized()
	}
	in, res := apierr.Decode[link](r)
	if res != nil {
		return res
	}
	to, err := oauth.Authorize(r, p.Project, oauth.AuthorizeRequest{
		Provider: in.Provider, RedirectTo: in.RedirectTo, CodeChallenge: in.CodeChallenge,
		CodeChallengeMethod: in.CodeChallengeMethod, Scopes: in.Scopes, LinkUserID: p.EndUser.ID,
	})
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(map[string]string{"url": to})
}

// Destroy disconnects a provider, unless it's the user's only way to sign in.
func Destroy(r *web.Request) *web.Response {
	p := access.From(r)
	if p.EndUser == nil || p.EndUser.Role == models.RoleService {
		return unauthorized()
	}
	db, err := projects.DB(r, p.Project)
	if err != nil {
		return apierr.Response(err)
	}

	user, err := endusers.UnlinkIdentity(r, db, p.EndUser.ID, r.PathValue("provider"))
	if err == nil {
		user, err = endusers.ForClient(r, db, user)
	}
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(user)
}

func unauthorized() *web.Response {
	return access.Deny(http.StatusUnauthorized, "send an end user's access token as Authorization: Bearer <jwt>")
}
