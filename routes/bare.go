package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"
)

// Bare holds the public, stateless project surfaces that agents and apps
// call with API keys: REST, auth, storage, realtime, functions and MCP.
// No session, CSRF or prefix applies here.
func Bare(route *routing.Router, cfg *config.Config) {
	platformBare(route, cfg)
	logicBare(route, cfg)
	oauthBare(route, cfg)
}
