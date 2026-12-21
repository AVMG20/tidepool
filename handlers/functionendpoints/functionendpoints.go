// Package functionendpoints serves HTTP functions at
// /functions/v1/{ref}/{slug}.
package functionendpoints

import (
	"errors"
	"io"
	"net/http"
	"slices"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/functions"
	"app/functions/tidepool"
	"app/services"
)

// blockedHeaders are the response headers a function may not send: they
// would set or clear the cookies and storage of the dashboard's origin,
// which function responses share.
var blockedHeaders = []string{"Set-Cookie", "Clear-Site-Data"}

// Handle answers every method by calling the function's Handle.
func Handle(r *web.Request) *web.Response {
	p := access.From(r)
	rt := services.From(r).Functions

	fn, err := rt.Lookup(r, p.Project.Ref, r.PathValue("slug"))
	if errors.Is(err, functions.ErrNotFound) || (err == nil && (!fn.HTTP || !fn.Enabled)) {
		return access.Deny(http.StatusNotFound, "function not found")
	}
	if err != nil {
		return apierr.Response(err)
	}
	if !fn.Public && p.User == nil && p.Token == nil && p.EndUser == nil {
		return access.Deny(http.StatusUnauthorized, "this function needs a key: send Authorization: Bearer <key>")
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		return access.Deny(http.StatusBadRequest, "could not read the request body")
	}
	req := &tidepool.Request{Method: r.Method, Path: "/" + r.PathValue("path"), Query: map[string]string{}, Headers: map[string]string{}, Body: body}
	for k := range r.URL.Query() {
		req.Query[k] = r.URL.Query().Get(k)
	}
	for k := range r.Header {
		req.Headers[k] = r.Header.Get(k)
	}

	reply, err := rt.Serve(r, p.Project.Ref, fn, req, functions.UserOf(p), "http")
	if err != nil {
		return apierr.Response(err)
	}
	if reply.Status == http.StatusNoContent {
		return web.NoContent()
	}

	res := web.Text(string(reply.Body)).WithStatus(reply.Status)
	for k, v := range reply.Headers {
		if slices.Contains(blockedHeaders, http.CanonicalHeaderKey(k)) {
			continue
		}
		res = res.WithHeader(k, v)
	}
	// Functions are user code served from the dashboard's origin: a sandbox
	// gives their pages an opaque origin, so they can't use its session.
	res.Header.Add("Content-Security-Policy", "sandbox allow-scripts allow-forms allow-popups allow-modals allow-downloads")
	return res.WithHeader("X-Content-Type-Options", "nosniff")
}
