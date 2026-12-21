// Package authsessions signs end users out at /auth/v1/{ref}/logout.
package authsessions

import (
	"encoding/json"
	"io"
	"net/http"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/endusers"
	"app/projects"
)

// Destroy ends the session of the access token the request carries, or of
// the refresh_token in the body (for when the access token has expired).
// ?scope=global ends all of the user's sessions, ?scope=others all but this
// one.
func Destroy(r *web.Request) *web.Response {
	p := access.From(r)
	var in struct {
		RefreshToken string `json:"refresh_token"`
	}
	if raw, _ := io.ReadAll(r.Body); len(raw) > 0 {
		if err := json.Unmarshal(raw, &in); err != nil {
			return access.Deny(http.StatusBadRequest, "invalid JSON body: "+err.Error())
		}
	}

	var session string
	switch {
	case in.RefreshToken != "":
		id, ok := endusers.SessionOf(p.Project, in.RefreshToken)
		if !ok {
			return apierr.New(http.StatusBadRequest, "invalid_grant", "the refresh token is malformed or was not issued by this project")
		}
		session = id
	case p.EndUser != nil:
		session, _ = p.EndUser.Claims["session_id"].(string)
	}
	if session == "" {
		return access.Deny(http.StatusUnauthorized, "send the user's access token as Authorization: Bearer <jwt>, or {\"refresh_token\": \"...\"} in the body")
	}

	db, err := projects.DB(r, p.Project)
	if err != nil {
		return apierr.Response(err)
	}
	if err := endusers.SignOut(r, db, session, r.URL.Query().Get("scope")); err != nil {
		return apierr.Response(err)
	}

	return web.NoContent()
}
