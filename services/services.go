package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/tursodb"
)

type Services struct {
	// Turso opens each project's database and carries the change bus that
	// realtime, webhooks and functions subscribe to.
	Turso *tursodb.Manager
}

func New(env *config.Env, app *laravel.App) Services {
	return Services{
		Turso: tursodb.NewManager(env.String("TIDEPOOL_DATA_DIR", "storage/projects")),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
