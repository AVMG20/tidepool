package routes

import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// API is the management API under /api (so /v1/... answers at /api/v1/...).
func API(route *routing.Router, cfg *config.Config) {
	route.Get("/version", version)

	platformAPI(route, cfg)
	logicAPI(route, cfg)
	oauthAPI(route, cfg)
}

func version(*web.Request) *web.Response {
	return web.JSON(map[string]string{"laravel": laravel.Version, "tidepool": "0.1.0"})
}
