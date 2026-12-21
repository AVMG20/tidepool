// Package jobretries puts a failed job back in the queue.
package jobretries

import (
	"net/http"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/functions"
)

// Store queues a failed job to run again now, with its attempts reset.
func Store(r *web.Request) *web.Response {
	id, err := r.PathInt("id")
	if err != nil {
		return access.Deny(http.StatusNotFound, "job not found")
	}
	job, err := functions.FindJob(r, access.From(r).Project, id)
	if err != nil {
		return apierr.Response(err)
	}

	retried, err := functions.RetryJob(r, job)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(retried)
}
