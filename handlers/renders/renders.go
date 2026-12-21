// Package renders serves resized and converted images at
// /storage/v1/{ref}/render/{bucket}/{path...}.
package renders

import (
	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/handlers/storageobjects"
	"app/objects"
	"app/services"
)

// Show renders ?width=&height=&format=webp|jpeg|png&quality=1-100&fit=cover|contain|fill.
func Show(r *web.Request) *web.Response {
	bucket, res := storageobjects.Readable(r)
	if res != nil {
		return res
	}
	t, err := objects.ParseTransform(r.URL.Query())
	if err != nil {
		return apierr.Response(err)
	}

	img, err := services.From(r).Objects.Render(r, access.From(r).Project.Ref, bucket.Name, r.PathValue("path"), t)
	if err != nil {
		return apierr.Response(err)
	}

	return storageobjects.Isolate(web.File(img.Path).
		WithHeader("Content-Type", img.ContentType).
		WithHeader("ETag", img.ETag).
		WithHeader("Cache-Control", storageobjects.CacheControl(bucket)))
}
