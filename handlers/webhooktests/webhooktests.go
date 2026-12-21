// Package webhooktests sends a sample event to a webhook.
package webhooktests

import (
	"net/http"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/services"
	"app/webhooks"
)

func Store(r *web.Request) *web.Response {
	project := access.From(r).Project
	id, err := r.PathInt("id")
	if err != nil {
		return access.Deny(http.StatusNotFound, "webhook not found")
	}
	wh, err := webhooks.Find(r, project, id)
	if err != nil {
		return apierr.Response(err)
	}

	delivery, err := services.From(r).Webhooks.Test(r, project, wh)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(delivery)
}
