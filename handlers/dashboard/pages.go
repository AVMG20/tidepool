package dashboard

import (
	"net/http"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/access"
	"app/activity"
	"app/backups"
	"app/endusers"
	"app/functions"
	"app/models"
	"app/oauth"
	"app/projects"
	"app/services"
	"app/tursodb"
)

func Overview(r *web.Request) *web.Response {
	stats, err := projects.ProjectStats(r, access.From(r).Project)
	if err != nil {
		return web.Fail(err)
	}
	tables, err := tablesOf(r)
	if err != nil {
		return web.Fail(err)
	}

	health, err := activity.Summary(r, access.From(r).Project, date.Now(r).Add(-24*time.Hour))
	if err != nil {
		return web.Fail(err)
	}

	return Render(r, "Project/Overview", inertia.Props{"stats": stats, "tables": tables, "health": health})
}

func TableEditor(r *web.Request) *web.Response {
	tables, err := tablesOf(r)
	if err != nil {
		return web.Fail(err)
	}

	db, err := projects.DB(r, access.From(r).Project)
	if err != nil {
		return web.Fail(err)
	}
	system, err := db.SystemTables(r)
	if err != nil {
		return web.Fail(err)
	}

	var table *tursodb.Table
	if name := r.PathValue("table"); name != "" {
		for _, t := range slices.Concat(tables, system) {
			if t.Name == name {
				table = &t
			}
		}
		if table == nil {
			return web.Abort(http.StatusNotFound)
		}
	}

	return Render(r, "Project/TableEditor", inertia.Props{"tables": tables, "system_tables": system, "table": table})
}

func SqlEditor(r *web.Request) *web.Response {
	tables, err := tablesOf(r)
	if err != nil {
		return web.Fail(err)
	}
	queries, err := model.Query[models.SavedQuery]().WhereEq("project_id", access.From(r).Project.ID).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return Render(r, "Project/SqlEditor", inertia.Props{"schema": tables, "queries": queries})
}

func Database(r *web.Request) *web.Response {
	tables, err := tablesOf(r)
	if err != nil {
		return web.Fail(err)
	}

	return Render(r, "Project/Database", inertia.Props{"tables": tables})
}

func Auth(r *web.Request) *web.Response {
	p := access.From(r)
	db, err := projects.DB(r, p.Project)
	if err != nil {
		return web.Fail(err)
	}
	users, err := endusers.Count(r, db)
	if err != nil {
		return web.Fail(err)
	}
	// A project with a users table of its own has no profiles; its accounts
	// are only in the system table.
	accounts := "_tp_users"
	if t, err := db.Schema(r, tursodb.UsersTable); err == nil && t.HasSystemColumns() {
		accounts = t.Name
	}
	providers, err := oauth.Providers(r, p.Project)
	if err != nil {
		return web.Fail(err)
	}
	elsewhere, err := oauth.ProvidersElsewhere(r, p.User, p.Project)
	if err != nil {
		return web.Fail(err)
	}
	redirects, err := oauth.Redirects(r, p.Project)
	if err != nil {
		return web.Fail(err)
	}

	return Render(r, "Project/Auth", inertia.Props{
		"users": users, "users_table": accounts,
		"providers": providers, "providers_elsewhere": elsewhere, "callback_url": oauth.CallbackURL(r), "redirects": redirects,
	})
}

func Storage(r *web.Request) *web.Response {
	project := access.From(r).Project
	store := services.From(r).Objects
	buckets, err := store.Buckets(r, project)
	if err != nil {
		return web.Fail(err)
	}

	var bucket *models.Bucket
	if name := r.PathValue("bucket"); name != "" {
		b, err := store.Bucket(r, project, name)
		if err != nil {
			return web.Abort(http.StatusNotFound)
		}
		bucket = &b
	}

	return Render(r, "Project/Storage", inertia.Props{"buckets": buckets, "bucket": bucket})
}

func ApiKeys(r *web.Request) *web.Response {
	tokens, err := projects.Tokens(r, access.From(r).Project)
	if err != nil {
		return web.Fail(err)
	}

	return Render(r, "Project/ApiKeys", inertia.Props{"tokens": tokens, "scopes": models.ProjectScopes})
}

func Docs(r *web.Request) *web.Response {
	tables, err := tablesOf(r)
	if err != nil {
		return web.Fail(err)
	}
	base, ref := BaseURL(r), access.From(r).Project.Ref

	return Render(r, "Project/Docs", inertia.Props{
		"tables":  tables,
		"section": r.PathValue("section"),
		"mcp_url": base + "/mcp/" + ref,
	})
}

func Settings(r *web.Request) *web.Response {
	project := access.From(r).Project
	list, err := services.From(r).Backups.List(project.Ref)
	if err != nil {
		return web.Fail(err)
	}
	secrets, err := functions.Secrets(r, project)
	if err != nil {
		return web.Fail(err)
	}

	return Render(r, "Project/Settings", inertia.Props{
		"secrets":      secrets,
		"backups":      list,
		"auto_backups": projects.AutoBackups(r),
		"max_manual":   backups.MaxManual,
	})
}

func tablesOf(r *web.Request) ([]tursodb.Table, error) {
	db, err := projects.DB(r, access.From(r).Project)
	if err != nil {
		return nil, err
	}
	tables, err := db.Tables(r)
	if tables == nil {
		tables = []tursodb.Table{}
	}
	return tables, err
}
