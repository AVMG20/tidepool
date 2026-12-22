package routes

import (
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/access"
	"app/activity"
	"app/functions"
	"app/handlers/apidocs"
	"app/handlers/dashboard"
	"app/handlers/functionendpoints"
	"app/handlers/functioninvocations"
	"app/handlers/functionjobs"
	"app/handlers/functionlogs"
	"app/handlers/functiontests"
	"app/handlers/jobretries"
	"app/handlers/logstats"
	"app/handlers/projectfunctions"
	"app/handlers/projecthooks"
	"app/handlers/projectlogs"
	"app/handlers/projectschedules"
	"app/handlers/projectsecrets"
	"app/handlers/projecttests"
	"app/handlers/projectwebhooks"
	"app/handlers/realtimesockets"
	"app/handlers/webhookdeliveries"
	"app/handlers/webhooksecrets"
	"app/handlers/webhooktests"
	"app/mcp"
	"app/models"
)

// testTimeout is for routes that may run a project's tests.
const testTimeout = functions.TestRunWait + functions.TestRunTimeout + 15*time.Second

// Owned by the logic & agents workstream (see SPEC.md).

func logicWeb(route *routing.Router, cfg *config.Config) {
	route.Middleware(auth.Authenticate{}).Prefix("/project/{ref}").Middleware(access.Project{}).Group(func(route *routing.Router) {
		route.Get("/functions", dashboard.Functions)
		route.Get("/functions/{slug}", dashboard.Function)
		route.Get("/webhooks", dashboard.Webhooks)
		route.Get("/logs", dashboard.Logs)
		route.Get("/realtime", dashboard.Realtime)
		route.Get("/mcp", dashboard.Mcp)
	})
}

func logicAPI(route *routing.Router, cfg *config.Config) {
	project := route.Prefix("/v1/projects/{ref}").Middleware(access.Project{})

	fns := project.Middleware(access.Scope(models.ScopeFunctions))
	fns.Get("/functions", projectfunctions.Index)
	fns.Post("/functions", projectfunctions.Store).Timeout(testTimeout)
	fns.Get("/functions/{slug}", projectfunctions.Show)
	fns.Patch("/functions/{slug}", projectfunctions.Update).Timeout(testTimeout)
	fns.Delete("/functions/{slug}", projectfunctions.Destroy)
	fns.Post("/functions/{slug}/invoke", functioninvocations.Store)
	fns.Post("/functions/{slug}/tests", functiontests.Store).Timeout(testTimeout)
	fns.Get("/functions/{slug}/logs", functionlogs.Index)
	fns.Post("/functions/{slug}/jobs", functionjobs.Store)
	fns.Post("/tests", projecttests.Store).Timeout(testTimeout)
	fns.Get("/hooks", projecthooks.Index)
	fns.Get("/schedules", projectschedules.Index)
	fns.Get("/jobs", functionjobs.Index)
	fns.Get("/logs", projectlogs.Index)
	fns.Get("/logs/stats", logstats.Index)
	fns.Delete("/jobs/{id}", functionjobs.Destroy)
	fns.Post("/jobs/{id}/retry", jobretries.Store)
	fns.Get("/secrets", projectsecrets.Index)
	fns.Put("/secrets/{name}", projectsecrets.Update)
	fns.Delete("/secrets/{name}", projectsecrets.Destroy)

	hooks := project.Middleware(access.Scope(models.ScopeWebhooks))
	hooks.Get("/webhooks", projectwebhooks.Index)
	hooks.Post("/webhooks", projectwebhooks.Store)
	hooks.Patch("/webhooks/{id}", projectwebhooks.Update)
	hooks.Delete("/webhooks/{id}", projectwebhooks.Destroy)
	hooks.Get("/webhooks/{id}/deliveries", webhookdeliveries.Index)
	hooks.Post("/webhooks/{id}/test", webhooktests.Store)
	hooks.Post("/webhooks/{id}/rotate-secret", webhooksecrets.Store)

	docs := project.Middleware(access.Scope(models.ScopeDataRead))
	docs.Get("/openapi.json", apidocs.JSON)
	docs.Get("/openapi.yaml", apidocs.YAML)
	docs.Get("/llms.txt", apidocs.LLMs)
}

func logicBare(route *routing.Router, cfg *config.Config) {
	fns := route.Prefix("/functions/v1/{ref}").Middleware(activity.RecordFailures{}, access.Client{})
	fns.Any("/{slug}", functionendpoints.Handle)
	fns.Any("/{slug}/{path...}", functionendpoints.Handle)

	route.Handle("/realtime/v1/{ref}", realtimesockets.Handler).
		Middleware(access.Client{}, access.Scope(models.ScopeRealtime)).
		Timeout(0)

	route.Any("/mcp", mcp.Serve).Middleware(access.Account{}).Timeout(testTimeout)
	route.Any("/mcp/{ref}", mcp.Serve).Middleware(access.Project{}).Timeout(testTimeout)
}
