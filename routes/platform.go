package routes

import (
	"net/http"
	"os"
	"strconv"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/access"
	"app/activity"
	"app/admin"
	"app/handlers/accounttokens"
	"app/handlers/adminbackups"
	"app/handlers/adminpages"
	"app/handlers/adminsettings"
	"app/handlers/adminusers"
	"app/handlers/apiprojects"
	"app/handlers/authsessions"
	"app/handlers/authtokens"
	"app/handlers/authuser"
	"app/handlers/backupdownloads"
	"app/handlers/backuprestores"
	"app/handlers/bucketobjects"
	"app/handlers/buckets"
	"app/handlers/columns"
	"app/handlers/dashboard"
	"app/handlers/databasedownloads"
	"app/handlers/docpages"
	"app/handlers/indexes"
	"app/handlers/invites"
	"app/handlers/nearest"
	"app/handlers/projectbackups"
	"app/handlers/projectfeatures"
	"app/handlers/projectlist"
	"app/handlers/projecttokens"
	"app/handlers/projectusers"
	"app/handlers/registrations"
	"app/handlers/renders"
	"app/handlers/rest"
	"app/handlers/savedqueries"
	"app/handlers/sessions"
	"app/handlers/signups"
	"app/handlers/sqlqueries"
	"app/handlers/storageobjects"
	"app/handlers/tables"
	"app/handlers/usersessions"
	"app/models"
	"app/objects"
)

// Owned by the platform workstream (see SPEC.md).

func platformWeb(route *routing.Router, cfg *config.Config) {
	route.Inertia("/", "Welcome")
	route.Get("/docs", docpages.Show)
	route.Get("/docs/{page...}", docpages.Show)
	route.Get("/llms.txt", docpages.LLMs)
	route.Get("/llms-full.txt", docpages.LLMsFull)
	route.Get("/skill.md", docpages.Skill)

	route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
		route.Get("/login", sessions.Create).Name("login")
		route.Post("/login", sessions.Store)
		route.Get("/register", registrations.Create).Name("register")
		route.Post("/register", registrations.Store)
	})

	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Post("/logout", sessions.Destroy).Name("logout")

		route.Get("/projects", projectlist.Index).Name("dashboard")
		route.Post("/projects", projectlist.Store)

		route.Prefix("/admin").Middleware(admin.Only{}).Group(func(route *routing.Router) {
			route.Get("/", adminpages.Index)
			route.Put("/settings", adminsettings.Update)
			route.Put("/backups", adminbackups.Update)
			route.Post("/invites", invites.Store)
			route.Delete("/invites/{id}", invites.Destroy)
			route.Patch("/users/{id}", adminusers.Update)
			route.Delete("/users/{id}", adminusers.Destroy)
		})

		route.Get("/account/tokens", accounttokens.Index)
		route.Post("/account/tokens", accounttokens.Store)
		route.Delete("/account/tokens/{id}", accounttokens.Destroy)

		route.Prefix("/project/{ref}").Middleware(access.Project{}).Group(func(route *routing.Router) {
			route.Get("/", dashboard.Overview)
			route.Get("/editor/{table?}", dashboard.TableEditor)
			route.Get("/sql", dashboard.SqlEditor)
			route.Get("/database", dashboard.Database)
			route.Get("/auth", dashboard.Auth)
			route.Get("/storage/{bucket?}", dashboard.Storage)
			route.Get("/api-keys", dashboard.ApiKeys)
			route.Get("/docs/{section?}", dashboard.Docs)
			route.Get("/settings", dashboard.Settings)
			route.Get("/database/download", databasedownloads.Show)
			route.Get("/backups/{id}/download", backupdownloads.Show)
		})
	})
}

func platformAPI(route *routing.Router, cfg *config.Config) {
	v1 := route.Prefix("/v1")

	account := v1.Middleware(access.Account{})
	account.Get("/projects", apiprojects.Index).Middleware(access.Scope(models.ScopeProjectsRead))
	account.Post("/projects", apiprojects.Store).Middleware(access.Scope(models.ScopeProjectsCreate))

	project := v1.Prefix("/projects/{ref}").Middleware(access.Project{})
	project.Get("/", apiprojects.Show)
	project.Patch("/", apiprojects.Update)
	project.Delete("/", apiprojects.Destroy)
	project.Get("/features", projectfeatures.Show)
	project.Patch("/features", projectfeatures.Update)

	project.Get("/tokens", projecttokens.Index)
	project.Post("/tokens", projecttokens.Store)
	project.Delete("/tokens/{id}", projecttokens.Destroy)

	read := project.Middleware(access.Scope(models.ScopeDataRead))
	read.Get("/tables", tables.Index)
	read.Get("/tables/{table}", tables.Show)
	read.Get("/buckets", buckets.Index)
	read.Get("/buckets/{name}/objects", bucketobjects.Index)

	schema := project.Middleware(access.Scope(models.ScopeSchemaWrite))
	schema.Post("/tables", tables.Store)
	schema.Patch("/tables/{table}", tables.Update)
	schema.Delete("/tables/{table}", tables.Destroy)
	schema.Post("/tables/{table}/columns", columns.Store)
	schema.Patch("/tables/{table}/columns/{column}", columns.Update)
	schema.Delete("/tables/{table}/columns/{column}", columns.Destroy)
	schema.Post("/tables/{table}/indexes", indexes.Store)
	schema.Delete("/indexes/{name}", indexes.Destroy)

	sql := project.Middleware(access.Scope(models.ScopeSQL))
	sql.Post("/sql", sqlqueries.Store)
	sql.Get("/queries", savedqueries.Index)
	sql.Post("/queries", savedqueries.Store)
	sql.Patch("/queries/{id}", savedqueries.Update)
	sql.Delete("/queries/{id}", savedqueries.Destroy)
	sql.Get("/database/download", databasedownloads.Show)
	sql.Get("/backups", projectbackups.Index)
	sql.Post("/backups", projectbackups.Store)
	sql.Delete("/backups/{id}", projectbackups.Destroy)
	sql.Get("/backups/{id}/download", backupdownloads.Show)
	sql.Post("/backups/{id}/restore", backuprestores.Store)

	users := project.Middleware(access.Scope(models.ScopeAuthAdmin))
	users.Get("/users", projectusers.Index)
	users.Post("/users", projectusers.Store)
	users.Delete("/users/{id}", projectusers.Destroy)
	users.Delete("/users/{id}/sessions", usersessions.Destroy)

	write := project.Middleware(access.Scope(models.ScopeDataWrite))
	write.Post("/buckets", buckets.Store)
	write.Patch("/buckets/{name}", buckets.Update)
	write.Delete("/buckets/{name}", buckets.Destroy)
	write.Delete("/buckets/{name}/objects/{path...}", bucketobjects.Destroy)
}

func platformBare(route *routing.Router, cfg *config.Config) {
	data := route.Prefix("/rest/v1/{ref}").Middleware(activity.RecordFailures{}, access.Client{})
	read := data.Middleware(access.Scope(models.ScopeDataRead))
	read.Get("/", rest.Schema)
	read.Get("/{table}", rest.Index)
	read.Get("/{table}/nearest", nearest.Index)
	read.Post("/{table}/nearest", nearest.Store)
	write := data.Middleware(access.Scope(models.ScopeDataWrite))
	write.Post("/{table}", rest.Store)
	write.Patch("/{table}", rest.Update)
	write.Delete("/{table}", rest.Destroy)

	users := route.Prefix("/auth/v1/{ref}").Middleware(activity.RecordFailures{}, access.Client{})
	signIn := users.Middleware(middleware.ThrottlePerMinute(30).WithBucket("end-user-auth"), access.Scope(models.ScopeDataRead))
	signIn.Post("/signup", signups.Store)
	signIn.Post("/token", authtokens.Store)
	signIn.Post("/logout", authsessions.Destroy)
	signIn.Put("/user", authuser.Update)
	users.Get("/user", authuser.Show)

	files := route.Prefix("/storage/v1/{ref}").Middleware(activity.RecordFailures{}, access.Client{})
	files.Get("/object/{bucket}/{path...}", storageobjects.Show)
	files.Match([]string{http.MethodPut, http.MethodPost}, "/object/{bucket}/{path...}", storageobjects.Store).
		Limits(web.Limits{Body: uploadCeiling(), Uploads: uploadCeiling()})
	files.Delete("/object/{bucket}/{path...}", storageobjects.Destroy)
	files.Get("/render/{bucket}/{path...}", renders.Show)
}

// uploadCeiling is the most an upload request may carry: the install's
// TIDEPOOL_MAX_UPLOAD_BYTES, which no bucket may raise, plus room for a
// multipart form's headers.
func uploadCeiling() int64 {
	n, err := strconv.ParseInt(os.Getenv("TIDEPOOL_MAX_UPLOAD_BYTES"), 10, 64)
	if err != nil || n <= 0 {
		n = objects.DefaultMaxUploadBytes
	}
	return n + 1<<20
}
