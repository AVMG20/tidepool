// Package storageobjects uploads, downloads and deletes files at
// /storage/v1/{ref}/object/{bucket}/{path...}.
package storageobjects

import (
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"path"
	"strconv"

	"go.laravel.com/rate"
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
	file, obj, err := services.From(r).Objects.File(access.From(r).Project.Ref, bucket.Name, r.PathValue("path"))
	if err != nil {
		return apierr.Response(err)
	}

	return Serve(r, bucket, file, obj.Name, obj.ContentType, obj.ETag)
}

// Serve sends a bucket's file from disk, as an attachment called name with
// ?download=1. It is kept from running as a page of this origin: an uploaded
// HTML or SVG file could otherwise script the dashboard with its viewer's
// session.
func Serve(r *web.Request, bucket models.Bucket, file, name, contentType, etag string) *web.Response {
	// Shared caches may keep public files for an hour.
	cache := "private, max-age=60"
	if bucket.ReadAccess == models.AccessPublic {
		cache = "public, max-age=3600"
	}
	res := web.File(file).
		WithHeader("Content-Type", contentType).
		WithHeader("ETag", etag).
		WithHeader("Cache-Control", cache).
		WithHeader("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self' data:; media-src 'self'; style-src 'unsafe-inline'").
		WithHeader("X-Content-Type-Options", "nosniff")
	if r.URL.Query().Get("download") == "1" {
		res = res.WithHeader("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(name)}))
	}
	return res
}

// Store uploads a file from a raw body or a multipart "file" field,
// replacing any file at the same path.
func Store(r *web.Request) *web.Response {
	p := access.From(r)
	store := services.From(r).Objects
	bucket, res := writable(r, "upload")
	if res != nil {
		return res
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

	obj, err := store.Put(r, p.Project, bucket, objects.Upload{Name: r.PathValue("path"), Body: body, ContentType: contentType, Actor: p.Actor("storage")})
	if err != nil {
		return apierr.Response(err)
	}
	quotas.Forget(r, p.Project.UserID)

	return web.JSON(obj)
}

func Destroy(r *web.Request) *web.Response {
	p := access.From(r)
	bucket, res := writable(r, "delete")
	if res != nil {
		return res
	}

	if err := services.From(r).Objects.Remove(r, p.Project, bucket, r.PathValue("path"), p.Actor("storage")); err != nil {
		return apierr.Response(err)
	}

	return web.NoContent()
}

// Readable finds the request's {bucket}, answering 401 or 403 unless the
// caller may read its {path}.
func Readable(r *web.Request) (models.Bucket, *web.Response) {
	p := access.From(r)
	bucket, err := services.From(r).Objects.Bucket(r, p.Project, r.PathValue("bucket"))
	if err != nil {
		return bucket, apierr.Response(err)
	}
	if !objects.CanRead(p, bucket, r.PathValue("path")) {
		return bucket, deny(r, bucket, false)
	}
	return bucket, nil
}

// writable finds the request's {bucket}, answering 401 or 403 unless the
// caller may change its {path}, and 429 once an end user goes past the
// bucket's rate of uploads or deletes (action).
func writable(r *web.Request, action string) (models.Bucket, *web.Response) {
	p := access.From(r)
	bucket, err := services.From(r).Objects.Bucket(r, p.Project, r.PathValue("bucket"))
	if err != nil {
		return bucket, apierr.Response(err)
	}
	if !objects.CanWrite(p, bucket, r.PathValue("path")) {
		return bucket, deny(r, bucket, true)
	}
	if p.Role() == models.RoleService {
		return bucket, nil
	}
	return bucket, throttle(r, bucket, action)
}

// throttle counts an end user's upload or delete against the bucket's
// per-user and whole-bucket rates.
func throttle(r *web.Request, bucket models.Bucket, action string) *web.Response {
	p := access.From(r)
	key := fmt.Sprintf("storage-%s:%s:%s", action, p.Project.Ref, bucket.Name)
	who := r.IP()
	if p.EndUser != nil {
		who = "user:" + p.EndUser.ID
	}

	limits := []struct {
		key, scope string
		perMinute  int
	}{
		{key + ":" + who, "per user", objects.UserUploadsPerMinute(bucket)},
		{key, "for the whole bucket", objects.BucketUploadsPerMinute(bucket)},
	}
	for _, l := range limits {
		if l.perMinute <= 0 {
			continue
		}
		_, err := rate.Attempt(r, l.key, rate.PerMinute(l.perMinute))
		tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err)
		if !ok {
			if err != nil {
				return apierr.Response(err)
			}
			continue
		}
		seconds := max(int(math.Ceil(tooMany.RetryAfter.Seconds())), 1)
		return access.Deny(http.StatusTooManyRequests, fmt.Sprintf("too many %ss: bucket %q allows %d per minute %s; retry in %d seconds", action, bucket.Name, l.perMinute, l.scope, seconds)).
			WithHeader("Retry-After", strconv.Itoa(seconds))
	}
	return nil
}

func deny(r *web.Request, bucket models.Bucket, write bool) *web.Response {
	p := access.From(r)
	status := http.StatusForbidden
	if access.Bearer(r) == "" {
		status = http.StatusUnauthorized
	}
	return access.Deny(status, objects.Denial(p, bucket, write))
}
