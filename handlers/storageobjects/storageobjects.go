// Package storageobjects uploads, downloads and deletes files at
// /storage/v1/{ref}/object/{bucket}/{path...}.
package storageobjects

import (
	"io"
	"mime"
	"net/http"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/models"
	"app/objects"
	"app/quotas"
	"app/services"
)

type upload struct {
	File *web.Upload `json:"file"`
}

// Show downloads a file. Files in public buckets need no key.
func Show(r *web.Request) *web.Response {
	bucket, res := Readable(r)
	if res != nil {
		return res
	}
	path, obj, err := services.From(r).Objects.File(access.From(r).Project.Ref, bucket.Name, r.PathValue("path"))
	if err != nil {
		return apierr.Response(err)
	}

	return Isolate(web.File(path).
		WithHeader("Content-Type", obj.ContentType).
		WithHeader("ETag", obj.ETag).
		WithHeader("Cache-Control", CacheControl(bucket)))
}

// Isolate keeps a stored file from running as a page of this origin: an
// uploaded HTML or SVG file could otherwise script the dashboard with its
// viewer's session.
func Isolate(res *web.Response) *web.Response {
	return res.WithHeader("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self' data:; media-src 'self'; style-src 'unsafe-inline'").
		WithHeader("X-Content-Type-Options", "nosniff")
}

// Store uploads a file from a raw body or a multipart "file" field,
// replacing any file at the same path.
func Store(r *web.Request) *web.Response {
	p := access.From(r)
	if res := writable(p); res != nil {
		return res
	}
	store := services.From(r).Objects
	bucket, err := store.Bucket(r, p.Project, r.PathValue("bucket"))
	if err != nil {
		return apierr.Response(err)
	}
	if err := quotas.CheckStorage(r, p.Project); err != nil {
		return apierr.Response(err)
	}

	body, contentType := io.Reader(r.Body), r.Header.Get("Content-Type")
	if mt, _, _ := mime.ParseMediaType(contentType); mt == "multipart/form-data" {
		form, err := r.Bind[upload]()
		if err != nil || form.File == nil {
			return access.Deny(http.StatusBadRequest, "send the file as the multipart field \"file\", or as the raw request body")
		}
		f, err := form.File.Open()
		if err != nil {
			return apierr.Response(err)
		}
		defer f.Close()
		body, contentType = f, form.File.ContentType()
	}

	obj, err := store.Put(r, p.Project, bucket, r.PathValue("path"), body, contentType)
	if err != nil {
		return apierr.Response(err)
	}
	quotas.Forget(r, p.Project.UserID)

	return web.JSON(obj)
}

func Destroy(r *web.Request) *web.Response {
	p := access.From(r)
	if res := writable(p); res != nil {
		return res
	}
	store := services.From(r).Objects
	bucket, err := store.Bucket(r, p.Project, r.PathValue("bucket"))
	if err != nil {
		return apierr.Response(err)
	}

	if err := store.Remove(p.Project.Ref, bucket.Name, r.PathValue("path")); err != nil {
		return apierr.Response(err)
	}

	return web.NoContent()
}

// CacheControl lets shared caches keep public files for an hour.
func CacheControl(bucket models.Bucket) string {
	if bucket.Public {
		return "public, max-age=3600"
	}
	return "private, max-age=60"
}

// Readable finds the request's {bucket}, answering 401 or 403 unless the
// caller may read it.
func Readable(r *web.Request) (models.Bucket, *web.Response) {
	p := access.From(r)
	bucket, err := services.From(r).Objects.Bucket(r, p.Project, r.PathValue("bucket"))
	if err != nil {
		return bucket, apierr.Response(err)
	}
	if !objects.CanRead(p, bucket) {
		if access.Bearer(r) == "" {
			return bucket, access.Deny(http.StatusUnauthorized, "this bucket is private: send an API key")
		}
		return bucket, access.Deny(http.StatusForbidden, "this bucket is private: use a service key or a signed-in user's JWT (the anon key can only read public buckets)")
	}
	return bucket, nil
}

func writable(p *access.Principal) *web.Response {
	if objects.CanWrite(p) {
		return nil
	}
	if p.User == nil && p.Token == nil && p.EndUser == nil {
		return access.Deny(http.StatusUnauthorized, "missing API key: send Authorization: Bearer <key>")
	}
	return access.Deny(http.StatusForbidden, "this key lacks the data:write scope")
}
