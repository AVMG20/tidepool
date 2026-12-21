// Package buckets is the management API's storage bucket resource.
package buckets

import (
	"net/http"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/objects"
	"app/services"
)

func Index(r *web.Request) *web.Response {
	buckets, err := services.From(r).Objects.Buckets(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(buckets)
}

func Store(r *web.Request) *web.Response {
	if !objects.CanManageBuckets(access.From(r)) {
		return access.Deny(http.StatusForbidden, objects.ManageDenial)
	}
	in, res := apierr.Decode[objects.BucketInput](r)
	if res != nil {
		return res
	}

	bucket, err := services.From(r).Objects.CreateBucket(r, access.From(r).Project, in)
	if err != nil {
		return apierr.Response(err)
	}

	return web.Created(bucket)
}

func Update(r *web.Request) *web.Response {
	if !objects.CanManageBuckets(access.From(r)) {
		return access.Deny(http.StatusForbidden, objects.ManageDenial)
	}
	in, res := apierr.Decode[objects.BucketInput](r)
	if res != nil {
		return res
	}

	bucket, err := services.From(r).Objects.UpdateBucket(r, access.From(r).Project, r.PathValue("name"), in)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(bucket)
}

func Destroy(r *web.Request) *web.Response {
	if !objects.CanManageBuckets(access.From(r)) {
		return access.Deny(http.StatusForbidden, objects.ManageDenial)
	}
	if err := services.From(r).Objects.DeleteBucket(r, access.From(r).Project, r.PathValue("name")); err != nil {
		return apierr.Response(err)
	}

	return web.NoContent()
}
