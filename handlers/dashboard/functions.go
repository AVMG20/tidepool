package dashboard

import (
	"errors"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/access"
	"app/activity"
	"app/functions"
	"app/openapi"
	"app/services"
	"app/tursodb"
	"app/webhooks"
)

func Functions(r *web.Request) *web.Response {
	project := access.From(r).Project
	fns, err := functions.List(r, project)
	if err != nil {
		return web.Fail(err)
	}
	secrets, err := functions.Secrets(r, project)
	if err != nil {
		return web.Fail(err)
	}

	triggers, err := functions.Triggers(r, project)
	if err != nil {
		return web.Fail(err)
	}
	schedules, err := functions.Schedules(r, project)
	if err != nil {
		return web.Fail(err)
	}
	jobs, err := functions.Jobs(r, project, functions.JobFilter{Limit: 50})
	if err != nil {
		return web.Fail(err)
	}

	return Render(r, "Project/Functions/Index", inertia.Props{
		"functions": fns,
		"secrets":   secrets,
		"hooks":     triggers,
		"schedules": schedules,
		"jobs":      jobs,
		"templates": functions.Templates,
	})
}

func Function(r *web.Request) *web.Response {
	project := access.From(r).Project
	fn, err := functions.Find(r, project, r.PathValue("slug"))
	if errors.Is(err, tursodb.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	logs, err := functions.Logs(r, fn, 100)
	if err != nil {
		return web.Fail(err)
	}
	jobs, err := functions.Jobs(r, project, functions.JobFilter{Function: fn.Slug, Limit: 50})
	if err != nil {
		return web.Fail(err)
	}
	tables, err := tableNames(r)
	if err != nil {
		return web.Fail(err)
	}

	return Render(r, "Project/Functions/Edit", inertia.Props{"function": fn, "logs": logs, "jobs": jobs, "tables": tables, "sdk": functions.Reference})
}

func Webhooks(r *web.Request) *web.Response {
	project := access.From(r).Project
	list, err := webhooks.List(r, project)
	if err != nil {
		return web.Fail(err)
	}
	deliveries, err := webhooks.Deliveries(r, project, 0, 100)
	if err != nil {
		return web.Fail(err)
	}
	tables, err := tableNames(r)
	if err != nil {
		return web.Fail(err)
	}

	return Render(r, "Project/Webhooks", inertia.Props{"webhooks": list, "deliveries": deliveries, "tables": tables})
}

func Logs(r *web.Request) *web.Response {
	q := r.URL.Query()
	filter := activity.Filter{Source: q.Get("source"), Level: q.Get("level")}
	entries, err := activity.List(r, access.From(r).Project, filter)
	if err != nil {
		filter = activity.Filter{}
		if entries, err = activity.List(r, access.From(r).Project, filter); err != nil {
			return web.Fail(err)
		}
	}

	return Render(r, "Project/Logs", inertia.Props{"entries": entries, "source": filter.Source, "level": filter.Level})
}

func Realtime(r *web.Request) *web.Response {
	tables, err := tableNames(r)
	if err != nil {
		return web.Fail(err)
	}

	return Render(r, "Project/Realtime", inertia.Props{"tables": tables, "realtime_url": openapi.WebSocketURL(BaseURL(r)) + "/realtime/v1/" + access.From(r).Project.Ref})
}

func Mcp(r *web.Request) *web.Response {
	base := BaseURL(r)
	return Render(r, "Project/Mcp", inertia.Props{"mcp_url": base + "/mcp/" + access.From(r).Project.Ref, "account_mcp_url": base + "/mcp"})
}

func tableNames(r *web.Request) ([]string, error) {
	db, err := services.From(r).Turso.Open(r, access.From(r).Project.Ref)
	if err != nil {
		return nil, err
	}
	return db.TableNames(r)
}
