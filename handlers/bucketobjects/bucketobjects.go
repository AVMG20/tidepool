// Package bucketobjects lists and deletes a bucket's files for the
// management API.
package bucketobjects

import (
	"net/http"
	"strconv"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/objects"
	"app/services"
)

// Index lists a bucket's files by name, ?prefix=&limit=(at most 1000)&offset=.
func Index(r *web.Request) *web.Response {
	project := access.From(r).Project
	store := services.From(r).Objects
	bucket, err := store.Bucket(r, project, r.PathValue("name"))
	if err != nil {
		return apierr.Response(err)
	}
	if !objects.CanRead(access.From(r), bucket, "") {
		return access.Deny(http.StatusForbidden, objects.Denial(access.From(r), bucket, false))
	}

	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	list, err := store.List(project.Ref, bucket.Name, q.Get("prefix"), limit, max(offset, 0))
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(list)
}

func Destroy(r *web.Request) *web.Response {
	p := access.From(r)
	store := services.From(r).Objects
	bucket, err := store.Bucket(r, p.Project, r.PathValue("name"))
	if err != nil {
		return apierr.Response(err)
	}
	if !objects.CanWrite(p, bucket, r.PathValue("path")) {
		return access.Deny(http.StatusForbidden, objects.Denial(p, bucket, true))
	}

	if err := store.Remove(r, p.Project, bucket, r.PathValue("path"), p.Actor("dashboard")); err != nil {
		return apierr.Response(err)
	}

	return web.NoContent()
}
