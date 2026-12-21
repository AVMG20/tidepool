// Package realtimesockets mounts the realtime WebSocket. The route's
// middleware has already resolved the project and checked the key.
package realtimesockets

import (
	"errors"
	"net/http"
	"time"

	"app/access"
	"app/realtime"
	"app/services"
)

var Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	p := access.From(r.Context())
	if auth, ok := AuthOf(p); ok {
		r = r.WithContext(realtime.WithAuth(r.Context(), auth))
	}
	services.From(r.Context()).Realtime.Serve(w, r, p.Project.Ref, p.Actor("realtime").IsClient())
})

// AuthOf keeps a connection opened with a JWT within that JWT's lifetime,
// extended by fresh tokens for the same user and role.
func AuthOf(p *access.Principal) (realtime.Auth, bool) {
	if p.EndUser == nil {
		return realtime.Auth{}, false
	}
	return realtime.Auth{
		Subject: p.EndUser.ID,
		Expires: expiry(p.EndUser),
		Verify: func(token string) (string, time.Time, error) {
			eu, err := access.VerifyJWT(p.Project, token)
			if err != nil {
				return "", time.Time{}, err
			}
			if eu.Role != p.EndUser.Role {
				return "", time.Time{}, errors.New("it has another role")
			}
			return eu.ID, expiry(eu), nil
		},
	}, true
}

func expiry(eu *access.EndUser) time.Time {
	exp, _ := eu.Claims["exp"].(float64)
	return time.Unix(int64(exp), 0)
}
