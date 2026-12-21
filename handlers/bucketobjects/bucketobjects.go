// Package bucketobjects lists and deletes a bucket's files for the
// management API.
package bucketobjects

import (
	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/services"
)

func Index(r *web.Request) *web.Response {
	project := access.From(r).Project
	store := services.From(r).Objects
	bucket, err := store.Bucket(r, project, r.PathValue("name"))
	if err != nil {
		return apierr.Response(err)
	}

	list, err := store.List(project.Ref, bucket.Name, r.URL.Query().Get("prefix"))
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
