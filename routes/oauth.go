package routes

import (
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"

	"app/access"
	"app/handlers/authproviders"
	"app/handlers/authredirects"
	"app/handlers/oauthauthorizations"
	"app/handlers/oauthcallbacks"
	"app/handlers/providercopies"
	"app/handlers/useridentities"
	"app/models"
)

// OAuth sign-in for projects' end users: each project's providers, and the
// shared authorize/callback flow.

func oauthWeb(route *routing.Router, cfg *config.Config) {
	route.Post("/project/{ref}/auth/provider-copies", providercopies.Store).Middleware(auth.Authenticate{}, access.Project{})
}

func oauthAPI(route *routing.Router, cfg *config.Config) {
	project := route.Prefix("/v1/projects/{ref}/auth").Middleware(access.Project{}, access.Scope(models.ScopeAuthAdmin))
	project.Get("/providers", authproviders.Index)
	project.Post("/providers", authproviders.Store)
	project.Patch("/providers/{slug}", authproviders.Update)
	project.Delete("/providers/{slug}", authproviders.Destroy)
	project.Get("/redirect-urls", authredirects.Show)
	project.Put("/redirect-urls", authredirects.Update)
}

func oauthBare(route *routing.Router, cfg *config.Config) {
	throttle := middleware.ThrottlePerMinute(60).WithBucket("end-user-oauth")
	route.Get("/auth/v1/oauth/callback", oauthcallbacks.Show).Middleware(throttle)
	users := route.Prefix("/auth/v1/{ref}").Middleware(access.Client{}, throttle)
	users.Get("/authorize", oauthauthorizations.Show)
	users.Post("/user/identities", useridentities.Store)
	users.Delete("/user/identities/{provider}", useridentities.Destroy)
}
