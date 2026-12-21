package services

import (
	"context"
	"path/filepath"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/httpclient"

	"app/backups"
	"app/egress"
	"app/functions"
	"app/objects"
	"app/realtime"
	"app/tursodb"
	"app/webhooks"
)

type Services struct {
	// Turso opens each project's database and carries the change bus that
	// realtime, webhooks and functions subscribe to.
	Turso *tursodb.Manager

	// Objects keeps buckets' files and their cached image renders.
	Objects *objects.Store

	// Backups keeps snapshots of project databases.
	Backups *backups.Store

	// Admins are the emails in TIDEPOOL_ADMIN_EMAILS, who administer the
	// install. Quota holds the default per-user limits and cached usage.
	Admins []string
	Quota  *Quota

	// Functions runs Go functions over HTTP and as write hooks; Webhooks
	// delivers changes to registered URLs; Realtime serves the WebSockets.
	Functions *functions.Runtime
	Webhooks  *webhooks.Dispatcher
	Realtime  *realtime.Hub

	// OAuth calls OAuth providers for end-user sign-in. A custom provider's
	// URLs come from users, so it is guarded like webhooks.
	OAuth *httpclient.Client
}

func New(env *config.Env, app *laravel.App) Services {
	turso := tursodb.NewManager(env.String("TIDEPOOL_DATA_DIR", "storage/projects"))
	allowPrivate := env.Bool("TIDEPOOL_ALLOW_PRIVATE_NETWORK", false)
	storage := env.String("TIDEPOOL_STORAGE_DIR", "storage")
	runtime := functions.NewRuntime(turso, egress.Client(functions.HTTPTimeout, allowPrivate))
	runtime.AppKey = env.String("APP_KEY", "")
	turso.OnWrite(runtime.Write)
	turso.OnRead(runtime.Read)
	store := objects.NewStore(storage, int64(env.Int("TIDEPOOL_IMAGE_CACHE_BYTES", 1<<30)))
	store.MaxUpload = int64(env.Int("TIDEPOOL_MAX_UPLOAD_BYTES", objects.DefaultMaxUploadBytes))
	store.BeforeUpload = runtime.BeforeUpload
	store.Changed = runtime.StorageChanged

	return Services{
		Turso:     turso,
		Objects:   store,
		Backups:   backups.NewStore(filepath.Join(storage, "backups"), turso),
		Admins:    env.List("TIDEPOOL_ADMIN_EMAILS"),
		Quota:     NewQuota(int64(env.Int("TIDEPOOL_DEFAULT_QUOTA_BYTES", 5<<30)), env.Int("TIDEPOOL_DEFAULT_MAX_PROJECTS", 100)),
		Functions: runtime,
		Webhooks:  webhooks.NewDispatcher(turso.Bus, egress.Client(webhooks.Timeout, allowPrivate)),
		Realtime:  realtime.NewHub(turso),
		OAuth:     httpclient.Transport(egress.Client(0, allowPrivate).Transport).Timeout(15 * time.Second),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
