package bootstrap

import (
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/inertia"
	"go.laravel.com/middleware"
	"go.laravel.com/web"
	"os"
	"strings"

	"app/admin"
	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/database/seeders"
	"app/endusers"
	"app/jobs"
	"app/listeners"
	"app/models"
	"app/projects"
	"app/quotas"
	"app/resources"
	"app/routes"
	"app/services"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			Web:      routes.Web,
			API:      routes.API,
			Channels: routes.Channels,
			Bare:     routes.Bare,
			Health:   "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			if proxies := os.Getenv("TRUSTED_PROXIES"); proxies != "" {
				m.Proxies = strings.Split(proxies, ",")
			}

			m.Replace(middleware.HandleCORS{
				Paths:          []string{"api/*", "rest/*", "auth/*", "storage/*", "functions/*", "mcp", "mcp/*"},
				ExposedHeaders: []string{"X-Total-Count", "Content-Range", "ETag"},
			})

			m.Web.Append(auth.Session[models.User]{})

			m.Web.Append(inertia.Middleware{
				Share:     share,
				ErrorPage: "Error",
			})
		},
		Views: resources.Views,

		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,
		Seeders:    seeders.All,

		Commands:  commands.All,
		Schedule:  commands.Schedule,
		Listeners: listeners.All,
		Jobs:      jobs.All,
		Ticks:     ticks,

		// quotas, projects and endusers build on services, so the functions
		// runtime gets its quota check, table renames their follow-up and
		// project databases their users table here rather than in
		// services.New.
		Services: laravel.BuildServices(func(env *config.Env, app *laravel.App) services.Services {
			s := services.New(env, app)
			s.Functions.CheckStorage = quotas.CheckStorage
			s.Turso.OnTableRename(projects.RenameTableReferences)
			s.Turso.OnOpen(endusers.EnsureProfiles)
			return s
		}),
	}
}

func share(r *web.Request) (inertia.Props, error) {
	var user any
	if u := models.CurrentUser(r); u != nil {
		usage, err := quotas.For(r, u)
		if err != nil {
			return nil, err
		}
		user = map[string]any{"id": u.ID, "name": u.Name, "email": u.Email, "is_admin": admin.Is(r, u), "usage": usage}
	}

	return inertia.Props{
		"name":      config.From(r).App.Name,
		"auth.user": user,
		"flash": map[string]any{
			"status": r.Session().Get("status"),
			"token":  r.Session().Get("token"),
		},
	}, nil
}
