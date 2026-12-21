package dashboard

import (
	"errors"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/access"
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

	return Render(r, "Project/Functions/Index", inertia.Props{"functions": fns, "secrets": secrets})
}

func Function(r *web.Request) *web.Response {
	fn, err := functions.Find(r, access.From(r).Project, r.PathValue("slug"))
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
	tables, err := tableNames(r)
	if err != nil {
		return web.Fail(err)
	}

	return Render(r, "Project/Functions/Edit", inertia.Props{"function": fn, "logs": logs, "tables": tables, "sdk": functions.Reference})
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
	tables, err := db.Tables(r)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(tables))
	for _, t := range tables {
		names = append(names, t.Name)
	}
	return names, nil
}
