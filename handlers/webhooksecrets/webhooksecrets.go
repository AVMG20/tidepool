// Package webhooksecrets rotates a webhook's signing secret.
package webhooksecrets

import (
	"net/http"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/webhooks"
)

// Store replaces the webhook's secret and returns the webhook with the new
// secret, which is shown only once.
func Store(r *web.Request) *web.Response {
	id, err := r.PathInt("id")
	if err != nil {
		return access.Deny(http.StatusNotFound, "webhook not found")
	}
	wh, err := webhooks.Find(r, access.From(r).Project, id)
	if err != nil {
		return apierr.Response(err)
	}

	rotated, err := webhooks.RotateSecret(r, wh)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(rotated)
}
