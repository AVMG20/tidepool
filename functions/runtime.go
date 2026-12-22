// Package functions runs Tidepool's Go functions: user code interpreted by
// yaegi in a sandbox, served over HTTP and run as hooks on row writes.
package functions

import (
	"cmp"
	"context"
	"crypto/hkdf"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"sync"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/activity"
	"app/functions/tidepool"
	"app/models"
	"app/tursodb"
)

const (
	HTTPTimeout = 10 * time.Second
	HookTimeout = 2 * time.Second
	JobTimeout  = 30 * time.Second

	cacheTTL     = 5 * time.Second
	maxUses      = 1000
	maxIdle      = 4
	idleExpiry   = 10 * time.Minute
	keepLogs     = 500
	asyncWorkers = 8
	// maxLogMessage caps the stored error of a run, which the function's
	// code chooses.
	maxLogMessage = 4 << 10
)

// Runtime compiles and runs functions. It keeps compiled interpreters per
// source and a short-lived cache of each project's functions and secrets.
type Runtime struct {
	turso   *tursodb.Manager
	fetch   *http.Client
	changes *tursodb.Queue

	// CheckStorage, when set, refuses function writes once the project's
	// owner has used up their storage quota.
	CheckStorage func(ctx context.Context, project *models.Project) error

	// AppKey is the server's APP_KEY, from which each project's key for
	// ctx.Encrypt is derived.
	AppKey string

	watchdog *watchdog

	// testing limits the test runs at once, and testingIn those of a project.
	// testbed is set in the runtime of
	// a single test, and takes what would go to the platform's database.
	testing   chan struct{}
	testingIn map[string]chan struct{}
	testbed   *testbed

	mu       sync.Mutex
	pools    map[string]*pool
	projects map[string]*projectState
	pruned   time.Time

	storageMu     sync.Mutex
	storageEvents []storageEvent

	runningJobs  int
	projectJobs  map[int64]int
	lastSchedule time.Time
}

type pool struct {
	idle []*program
	used time.Time
}

type projectState struct {
	project   models.Project
	functions []models.Function
	secrets   map[string]string
	loaded    time.Time
}

// NewRuntime runs functions against turso's databases; fetch is the client
// behind ctx.Fetch.
func NewRuntime(turso *tursodb.Manager, fetch *http.Client) *Runtime {
	return &Runtime{
		turso:     turso,
		fetch:     fetch,
		changes:   turso.Bus.Queue(),
		watchdog:  newWatchdog(),
		testing:   make(chan struct{}, maxTestRuns),
		testingIn: map[string]chan struct{}{},
		pools:     map[string]*pool{},
		projects:  map[string]*projectState{},
	}
}

// Forget drops the cached functions and secrets of a project after they change.
func (rt *Runtime) Forget(ref string) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	delete(rt.projects, ref)
}

// Result is the outcome of one invocation.
type Result struct {
	Value    any
	Err      error
	Logs     []string
	Duration time.Duration
	// Message replaces the "<trigger> ok" line logged for a success.
	Message string
}

type invocation struct {
	state   *projectState
	fn      models.Function
	trigger string
	entry   string
	timeout time.Duration
	user    tidepool.User
	tx      *sql.Tx
	req     *tidepool.Request
	write   *tidepool.Write
	job     *tidepool.Job
}

func (rt *Runtime) invoke(ctx context.Context, inv invocation) Result {
	ctx, cancel := context.WithTimeout(ctx, inv.timeout)
	defer cancel()
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	defer rt.watchdog.track(stop)()
	start := time.Now()

	if inv.fn.BuildError != nil {
		return Result{Err: fmt.Errorf("function %s has a build error: %s", inv.fn.Slug, *inv.fn.BuildError)}
	}
	pdb, err := rt.turso.Open(ctx, inv.state.project.Ref)
	if err != nil {
		return Result{Err: err}
	}
	prog, err := rt.acquire(inv.state.project.Ref, inv.fn.Source)
	if err != nil {
		return Result{Err: fmt.Errorf("function %s does not build: %w", inv.fn.Slug, err)}
	}
	if (inv.entry == entryHandle && !prog.handle) || (inv.entry == entryHook && !prog.hook) || (inv.entry == entryJob && !prog.job) {
		rt.release(prog, true)
		return Result{Err: fmt.Errorf("function %s has no %s function", inv.fn.Slug, map[string]string{entryHandle: "Handle", entryHook: "Hook", entryJob: "Job"}[inv.entry])}
	}

	actor := tursodb.Actor{Role: models.RoleService, UserID: inv.user.ID, Claims: inv.user.Claims, Source: "function"}
	var quota func() error
	if rt.CheckStorage != nil {
		quota = func() error { return rt.CheckStorage(ctx, &inv.state.project) }
	}
	c := tidepool.NewContext(tidepool.Options{
		Ctx:      ctx,
		DB:       tidepool.NewDB(ctx, pdb, inv.tx, actor, quota),
		User:     inv.user,
		Project:  inv.state.project.Ref,
		Function: inv.fn.Slug,
		Env:      inv.state.secrets,
		Fetch:    rt.fetch,
		Key:      ProjectKey(rt.AppKey, inv.state.project.Ref),
		Queue: func(function string, payload any, delay time.Duration) error {
			return rt.queue(ctx, inv.state, function, payload, delay)
		},
	})

	value, err, ok := prog.call(ctx, inv.entry, slot{ctx: c, req: inv.req, write: inv.write, job: inv.job})
	rt.release(prog, ok)
	switch {
	case err != nil && errors.Is(context.Cause(ctx), errMemory):
		err = &tidepool.Error{Status: http.StatusServiceUnavailable, Message: fmt.Sprintf("function %s was stopped because the server is low on memory; keep data in the database rather than in large slices, maps or strings", inv.fn.Slug)}
	case errors.Is(err, context.DeadlineExceeded):
		err = &tidepool.Error{Status: http.StatusGatewayTimeout, Message: fmt.Sprintf("function %s timed out after %s", inv.fn.Slug, inv.timeout)}
	}
	return Result{Value: value, Err: err, Logs: c.Logs(), Duration: time.Since(start)}
}

// ProjectKey derives a project's encryption key from the server's APP_KEY,
// so no two projects can open each other's values. It is nil without an
// APP_KEY.
func ProjectKey(appKey, ref string) []byte {
	if appKey == "" {
		return nil
	}
	key, err := hkdf.Key(sha256.New, []byte(appKey), nil, "tidepool functions encryption v1 "+ref, 32)
	if err != nil {
		return nil
	}
	return key
}

// acquire takes an idle interpreter for source, or compiles one. They are
// pooled per project: package-level variables outlive a call, so a project
// must not see another's even when their sources are the same.
func (rt *Runtime) acquire(ref, source string) (*program, error) {
	key := programKey(ref, source)
	rt.mu.Lock()
	if p := rt.pools[key]; p != nil && len(p.idle) > 0 {
		prog := p.idle[len(p.idle)-1]
		p.idle = p.idle[:len(p.idle)-1]
		p.used = time.Now()
		rt.mu.Unlock()
		return prog, nil
	}
	rt.mu.Unlock()

	prog, err := compile(source)
	if err != nil {
		return nil, err
	}
	prog.key = key
	return prog, nil
}

func (rt *Runtime) release(prog *program, healthy bool) {
	rt.mu.Lock()
	defer rt.mu.Unlock()

	now := time.Now()
	if now.Sub(rt.pruned) > time.Minute {
		for k, p := range rt.pools {
			if now.Sub(p.used) > idleExpiry {
				delete(rt.pools, k)
			}
		}
		rt.pruned = now
	}
	if !healthy || prog.uses >= maxUses {
		return
	}
	p := rt.pools[prog.key]
	if p == nil {
		p = &pool{}
		rt.pools[prog.key] = p
	}
	p.used = now
	if len(p.idle) < maxIdle {
		p.idle = append(p.idle, prog)
	}
}

func programKey(ref, source string) string {
	sum := sha256.Sum256([]byte(source))
	return ref + "/" + hex.EncodeToString(sum[:])
}

// state returns the project's functions and secrets, cached for a few
// seconds. It returns nil when no project has this ref.
func (rt *Runtime) state(ctx context.Context, ref string) (*projectState, error) {
	rt.mu.Lock()
	s := rt.projects[ref]
	rt.mu.Unlock()
	if s != nil && (rt.testbed != nil || time.Since(s.loaded) < cacheTTL) {
		return s, nil
	}

	project, err := model.Query[models.Project]().WhereEq("ref", ref).First(ctx)
	if errors.As(err, new(*db.NotFoundError)) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	fns, err := model.Query[models.Function]().WhereEq("project_id", project.ID).OrderBy("slug").Get(ctx)
	if err != nil {
		return nil, err
	}
	secrets, err := model.Query[models.Secret]().WhereEq("project_id", project.ID).Get(ctx)
	if err != nil {
		return nil, err
	}

	s = &projectState{project: project, functions: fns, secrets: map[string]string{}, loaded: time.Now()}
	for _, sec := range secrets {
		s.secrets[sec.Name] = sec.Value
	}
	rt.mu.Lock()
	rt.projects[ref] = s
	rt.mu.Unlock()
	return s, nil
}

func (s *projectState) function(slug string) (models.Function, bool) {
	for _, fn := range s.functions {
		if fn.Slug == slug {
			return fn, true
		}
	}
	return models.Function{}, false
}

// hooked returns the enabled functions attached to event on table.
func (s *projectState) hooked(table, event string) []models.Function {
	var out []models.Function
	for _, fn := range s.functions {
		if !fn.Enabled {
			continue
		}
		if slices.ContainsFunc(fn.Hooks.V, func(h models.FunctionHook) bool {
			return h.Event == event && hookMatches(h.Table, table)
		}) {
			out = append(out, fn)
		}
	}
	return out
}

// record stores an invocation and its log lines in function_logs.
func (rt *Runtime) record(ctx context.Context, fn models.Function, trigger string, res Result, status int) {
	if rt.testbed != nil {
		rt.testbed.record(fn, trigger, res)
		return
	}
	logs := make([]models.FunctionLog, 0, len(res.Logs)+1)
	for _, line := range res.Logs {
		logs = append(logs, models.FunctionLog{ProjectID: fn.ProjectID, FunctionID: fn.ID, Trigger: trigger, Level: "log", Message: line})
	}

	level, message := "info", cmp.Or(res.Message, trigger+" ok")
	if res.Err != nil {
		level, message = "error", res.Err.Error()
	}
	logs = append(logs, models.FunctionLog{
		ProjectID:  fn.ProjectID,
		FunctionID: fn.ID,
		Trigger:    trigger,
		Level:      level,
		Message:    activity.Truncate(message, maxLogMessage),
		Status:     int64(status),
		DurationMS: float64(res.Duration.Microseconds()) / 1000,
	})
	if err := model.CreateMany(ctx, logs); err != nil {
		laravel.Report(ctx, fmt.Errorf("recording logs of function %s: %w", fn.Slug, err))
		return
	}
	if rand.IntN(20) == 0 {
		trimLogs(ctx, fn.ID)
	}
}

// trimLogs keeps a function's newest keepLogs runs. A run's ctx.Log lines
// are stored just before the row that closes it, so they go with it.
func trimLogs(ctx context.Context, functionID int64) {
	ids, err := model.Query[models.FunctionLog]().WhereEq("function_id", functionID).WhereIn("level", []string{"info", "error"}).
		OrderByDesc("id").Offset(keepLogs).Limit(1).Pluck[int64](ctx, "id")
	if err != nil || len(ids) == 0 {
		return
	}
	model.Query[models.FunctionLog]().WhereEq("function_id", functionID).WhereLe("id", ids[0]).Delete(ctx)
}
