// Package renders serves resized and converted images at
// /storage/v1/{ref}/render/{bucket}/{path...}.
package renders

import (
	"path"
	"strings"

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

	name := r.PathValue("path")
	img, err := services.From(r).Objects.Render(r, access.From(r).Project.Ref, bucket.Name, name, t)
	if err != nil {
		return apierr.Response(err)
	}

	name = strings.TrimSuffix(name, path.Ext(name)) + path.Ext(img.Path)
	return storageobjects.Serve(r, bucket, img.Path, name, img.ContentType, img.ETag)
}
