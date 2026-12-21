// Package webhookdeliveries lists a webhook's delivery attempts.
package webhookdeliveries

import (
	"net/http"
	"strconv"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/webhooks"
)

func Index(r *web.Request) *web.Response {
	project := access.From(r).Project
	id, err := r.PathInt("id")
	if err != nil {
		return access.Deny(http.StatusNotFound, "webhook not found")
	}
	if _, err := webhooks.Find(r, project, id); err != nil {
		return apierr.Response(err)
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))

	deliveries, err := webhooks.Deliveries(r, project, id, limit)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(deliveries)
}
