// Package functionjobs is the management API's job queue: jobs waiting for
// (or given up on by) a function's Job entry point.
package functionjobs

import (
	"net/http"
	"strconv"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/functions"
	"app/services"
)

func Index(r *web.Request) *web.Response {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))

	jobs, err := functions.Jobs(r, access.From(r).Project, functions.JobFilter{Function: q.Get("function"), Status: q.Get("status"), Limit: limit})
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(jobs)
}

func Store(r *web.Request) *web.Response {
	project := access.From(r).Project
	fn, err := functions.Find(r, project, r.PathValue("slug"))
	if err != nil {
		return apierr.Response(err)
	}
	in, res := apierr.Decode[functions.QueueInput](r)
	if res != nil {
		return res
	}

	job, err := services.From(r).Functions.Enqueue(r, project, fn, in)
	if err != nil {
		return apierr.Response(err)
	}

	return web.Created(job)
}

func Destroy(r *web.Request) *web.Response {
	id, err := r.PathInt("id")
	if err != nil {
		return access.Deny(http.StatusNotFound, "job not found")
	}
	job, err := functions.FindJob(r, access.From(r).Project, id)
	if err != nil {
		return apierr.Response(err)
	}

	if err := functions.DeleteJob(r, job); err != nil {
		return apierr.Response(err)
	}

	return web.NoContent()
}
