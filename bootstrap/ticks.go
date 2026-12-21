package bootstrap

import (
	"context"
	"time"

	laravel "go.laravel.com"

	"app/projects"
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
	{
		// Daily project backups, when an admin turned them on.
		Name:  "backups:auto",
		Every: projects.AutoBackupTick,
		When:  serverOnly,
		Run:   projects.RunAutoBackups,
	},
}

func serverOnly(host laravel.Host) bool { return host.IsServer() }
