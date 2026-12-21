// Package realtimesockets mounts the realtime WebSocket. The route's
// middleware has already resolved the project and checked the key.
package realtimesockets

import (
	"net/http"

	"app/access"
	"app/services"
)

var Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	p := access.From(r.Context())
	services.From(r.Context()).Realtime.Serve(w, r, p.Project.Ref, p.Actor("realtime").IsClient())
})
