package bootstrap

import (
	"context"
	"time"

	laravel "go.laravel.com"

	"app/services"
)

// ticks drain the change bus in the server process: on_* function hooks
// and webhook deliveries run here, after commit, off the writers' requests.
var ticks = []laravel.Tick{
	{
		Name:        "functions:on-hooks",
		Every:       250 * time.Millisecond,
		Immediately: true,
		When:        serverOnly,
		Run: func(ctx context.Context) error {
			return services.From(ctx).Functions.RunAsyncHooks(ctx)
		},
	},
	{
		Name:        "webhooks:deliver",
		Every:       250 * time.Millisecond,
		Immediately: true,
		When:        serverOnly,
		Run: func(ctx context.Context) error {
			return services.From(ctx).Webhooks.Run(ctx)
		},
	},
}

func serverOnly(host laravel.Host) bool { return host.IsServer() }
