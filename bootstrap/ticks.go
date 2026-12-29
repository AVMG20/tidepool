package bootstrap

import (
	"context"
	"errors"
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
		// Starts due jobs in the background, up to the free workers.
		Name:        "functions:jobs",
		Every:       500 * time.Millisecond,
		Immediately: true,
		When:        serverOnly,
		Run: func(ctx context.Context) error {
			return services.From(ctx).Functions.RunJobs(ctx)
		},
	},
	{
		// Lets the jobs and webhook deliveries in progress record their
		// outcome before the process exits; the shutdown run is the one
		// that matters.
		Name:          "functions:drain-jobs",
		Every:         24 * time.Hour,
		RunOnShutdown: true,
		When:          serverOnly,
		Run: func(ctx context.Context) error {
			app := services.From(ctx)
			return errors.Join(app.Functions.WaitJobs(ctx), app.Webhooks.Wait(ctx))
		},
	},
	{
		// Queues a job for each schedule firing; the jobs tick runs them.
		Name:        "functions:schedules",
		Every:       5 * time.Second,
		Immediately: true,
		When:        serverOnly,
		Run: func(ctx context.Context) error {
			return services.From(ctx).Functions.RunSchedules(ctx)
		},
	},
	{
		// Frees the memory of functions that are no longer called.
		Name:  "functions:prune",
		Every: time.Minute,
		When:  serverOnly,
		Run: func(ctx context.Context) error {
			services.From(ctx).Functions.Prune(time.Now())
			return nil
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
