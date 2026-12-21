// Package authtokens issues end-user sessions at /auth/v1/{ref}/token: with
// a password (the default grant), with ?grant_type=refresh_token for the
// next access token of a session, or with ?grant_type=pkce for the one-time
// code an OAuth sign-in redirected back with.
package authtokens

import (
	"net/http"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/endusers"
	"app/projects"
)

type grant struct {
	GrantType    string `json:"grant_type"`
	Email        string `json:"email"`
	Password     string `json:"password"`
	RefreshToken string `json:"refresh_token"`
	AuthCode     string `json:"auth_code"`
	CodeVerifier string `json:"code_verifier"`
}

func Store(r *web.Request) *web.Response {
	in, res := apierr.Decode[grant](r)
	if res != nil {
		return res
	}
	if t := r.URL.Query().Get("grant_type"); t != "" {
		in.GrantType = t
	}
	project := access.From(r).Project
	db, err := projects.DB(r, project)
	if err != nil {
		return apierr.Response(err)
	}

	switch in.GrantType {
	case "", "password":
		user, err := endusers.Authenticate(r, db, in.Email, in.Password)
		if err != nil {
			return apierr.Response(err)
		}
		session, err := endusers.StartSession(r, db, project, user, r.UserAgent())
		if err != nil {
			return apierr.Response(err)
		}
		return web.JSON(session)

	case "refresh_token":
		if in.RefreshToken == "" {
			return apierr.New(http.StatusBadRequest, "invalid_grant", "send the refresh_token from the last session as {\"refresh_token\": \"...\"}")
		}
		session, err := endusers.Refresh(r, db, project, in.RefreshToken, r.UserAgent())
		if err != nil {
			return apierr.Response(err)
		}
		return web.JSON(session)

	case "pkce":
		session, err := endusers.ExchangeAuthCode(r, db, project, in.AuthCode, in.CodeVerifier, r.UserAgent())
		if err != nil {
			return apierr.Response(err)
		}
		return web.JSON(session)
	}
	return apierr.New(http.StatusBadRequest, "unsupported_grant_type", "grant_type must be password (the default), refresh_token or pkce")
}
