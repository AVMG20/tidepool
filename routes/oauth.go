package routes

import (
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"

	"app/access"
	"app/handlers/apioauthconnections"
	"app/handlers/authproviders"
	"app/handlers/authredirects"
	"app/handlers/oauthauthorizations"
	"app/handlers/oauthcallbacks"
	"app/handlers/oauthconnections"
	"app/handlers/useridentities"
	"app/models"
)

// OAuth sign-in for projects' end users: account-level connections, their
// per-project enablement, and the shared authorize/callback flow.

func oauthWeb(route *routing.Router, cfg *config.Config) {
	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Get("/account/oauth", oauthconnections.Index)
		route.Post("/account/oauth", oauthconnections.Store)
		route.Put("/account/oauth/{id}", oauthconnections.Update)
		route.Delete("/account/oauth/{id}", oauthconnections.Destroy)
	})
}

func oauthAPI(route *routing.Router, cfg *config.Config) {
	v1 := route.Prefix("/v1")

	account := v1.Middleware(access.Account{})
	account.Get("/oauth/connections", apioauthconnections.Index)
	account.Post("/oauth/connections", apioauthconnections.Store)
	account.Patch("/oauth/connections/{id}", apioauthconnections.Update)
	account.Delete("/oauth/connections/{id}", apioauthconnections.Destroy)

	project := v1.Prefix("/projects/{ref}/auth").Middleware(access.Project{}, access.Scope(models.ScopeAuthAdmin))
	project.Get("/providers", authproviders.Index)
	project.Put("/providers/{slug}", authproviders.Update)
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
