// Package projectwebhooks is the management API's webhook resource.
package projectwebhooks

import (
	"net/http"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/webhooks"
)

func Index(r *web.Request) *web.Response {
	list, err := webhooks.List(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(list)
}

// Store creates a webhook and returns it with its secret, shown only once.
func Store(r *web.Request) *web.Response {
	in, res := apierr.Decode[webhooks.Input](r)
	if res != nil {
		return res
	}

	created, err := webhooks.Create(r, access.From(r).Project, in)
	if err != nil {
		return apierr.Response(err)
	}

	return web.Created(created)
}

func Update(r *web.Request) *web.Response {
	id, err := r.PathInt("id")
	if err != nil {
		return access.Deny(http.StatusNotFound, "webhook not found")
	}
	wh, err := webhooks.Find(r, access.From(r).Project, id)
	if err != nil {
		return apierr.Response(err)
	}
	in, res := apierr.Decode[webhooks.Input](r)
	if res != nil {
		return res
	}

	wh, err = webhooks.Update(r, wh, in)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(wh)
}

func Destroy(r *web.Request) *web.Response {
	id, err := r.PathInt("id")
	if err != nil {
		return access.Deny(http.StatusNotFound, "webhook not found")
	}
	wh, err := webhooks.Find(r, access.From(r).Project, id)
	if err != nil {
		return apierr.Response(err)
	}

	if err := webhooks.Delete(r, wh); err != nil {
		return apierr.Response(err)
	}

	return web.NoContent()
}
