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
	if !objects.CanRead(access.From(r), bucket) {
		return access.Deny(http.StatusForbidden, "this bucket is private: the anon key can only list public buckets")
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
	project := access.From(r).Project
	store := services.From(r).Objects
	bucket, err := store.Bucket(r, project, r.PathValue("name"))
	if err != nil {
		return apierr.Response(err)
	}

	if err := store.Remove(project.Ref, bucket.Name, r.PathValue("path")); err != nil {
		return apierr.Response(err)
	}

	return web.NoContent()
}
