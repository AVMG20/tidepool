package functions

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"app/functions/tidepool"
	"app/models"
	"app/tursodb"
)

// Events a function hook may attach to. before_select scopes the reads of
// clients (the anon key and end users) with w.Where, w.Filter and w.Or, or
// denies them. Writes run in three phases: before_* runs in the write's
// transaction before the row is written (validate, Reject, change w.New);
// after_* runs in the same transaction once the row is stored (write
// elsewhere, or Reject to roll everything back); on_* runs after commit, off
// the change bus, for side effects such as emails.
var Events = []string{
	"before_select",
	"before_insert", "before_update", "before_delete",
	"after_insert", "after_update", "after_delete",
	"on_insert", "on_update", "on_delete",
}

// Write is the tursodb write hook. It runs the enabled before_* or after_*
// functions for the write's table inside its transaction. A function's error
// rejects the write; a before hook's changes to w.New are written.
func (rt *Runtime) Write(ctx context.Context, w *tursodb.Write) error {
	state, err := rt.state(ctx, w.Project)
	if err != nil || state == nil {
		return err
	}

	phase := w.Phase
	if phase == "" {
		phase = "before"
	}
	event := phase + "_" + w.Op
	for _, fn := range state.hooked(w.Table.Name, event) {
		write := sdkWrite(phase, w.Op, w.Table.Name, w.New, w.Old, w.Actor)
		res := rt.invoke(ctx, invocation{state: state, fn: fn, trigger: event, entry: entryHook, timeout: HookTimeout, user: write.User, tx: w.Tx, write: write})
		rt.record(ctx, fn, event, res, statusOf(res.Err, http.StatusOK))
		if res.Err != nil {
			return rejection(fn, event, res.Err)
		}
		if phase == "before" && w.Op != "delete" {
			w.New = write.New
		}
	}
	return nil
}

// Read is the tursodb read hook. It runs the enabled before_select functions
// for a client's read of a table and adds the conditions they set to the
// read's scope. A function that rejects, fails, times out or sets an invalid
// condition denies the read. Successful runs are only logged when the hook
// logs something, since reads are frequent.
func (rt *Runtime) Read(ctx context.Context, r *tursodb.Read) error {
	state, err := rt.state(ctx, r.Project)
	if err != nil || state == nil {
		return err
	}

	const event = "before_select"
	for _, fn := range state.hooked(r.Table.Name, event) {
		write := sdkWrite("before", "select", r.Table.Name, nil, nil, r.Actor)
		res := rt.invoke(ctx, invocation{state: state, fn: fn, trigger: event, entry: entryHook, timeout: HookTimeout, user: write.User, write: write})
		if res.Err == nil {
			scope := readScope(write)
			if err := scope.Check(r.Table); err != nil {
				res.Err = &tidepool.Error{Status: http.StatusInternalServerError, Message: fmt.Sprintf("hook %s set an invalid read scope: %s", fn.Slug, strings.TrimPrefix(err.Error(), "invalid: "))}
			}
			r.Scope = append(r.Scope, scope...)
		}
		if res.Err != nil || len(res.Logs) > 0 {
			rt.record(ctx, fn, event, res, statusOf(res.Err, http.StatusOK))
		}
		if res.Err != nil {
			return rejection(fn, event, res.Err)
		}
	}
	return nil
}

// readScope converts the conditions a before_select hook set.
func readScope(w *tidepool.Write) tursodb.Scope {
	var scope tursodb.Scope
	for _, group := range w.Scope() {
		filters := make([]tursodb.Filter, len(group))
		for i, c := range group {
			filters[i] = tursodb.Filter{Column: c.Column, Op: c.Op, Value: c.Value}
		}
		scope = append(scope, filters)
	}
	return scope
}

// RunAsyncHooks runs the on_* hooks for the changes committed since the
// last run. The server calls it from a tick.
func (rt *Runtime) RunAsyncHooks(ctx context.Context) error {
	type job struct {
		inv invocation
		res Result
	}
	var jobs []*job

	for _, c := range drain(rt.changes) {
		if c.Record == nil && c.OldRecord == nil {
			continue
		}
		state, err := rt.state(ctx, c.Project)
		if err != nil {
			return err
		}
		if state == nil {
			continue
		}
		op := strings.ToLower(c.Type)
		event := "on_" + op
		for _, fn := range state.hooked(c.Table, event) {
			write := sdkWrite("on", op, c.Table, c.Record, c.OldRecord, tursodb.Actor{Role: models.RoleService, Source: c.Source})
			jobs = append(jobs, &job{inv: invocation{state: state, fn: fn, trigger: event, entry: entryHook, timeout: HookTimeout, user: write.User, write: write}})
		}
	}
	storage, err := rt.storageInvocations(ctx)
	if err != nil {
		return err
	}
	for _, inv := range storage {
		jobs = append(jobs, &job{inv: inv})
	}

	var wg sync.WaitGroup
	limit := make(chan struct{}, asyncWorkers)
	for _, j := range jobs {
		limit <- struct{}{}
		wg.Go(func() {
			defer func() { <-limit }()
			j.res = rt.invoke(ctx, j.inv)
		})
	}
	wg.Wait()

	for _, j := range jobs {
		rt.record(ctx, j.inv.fn, j.inv.trigger, j.res, statusOf(j.res.Err, http.StatusOK))
	}
	return nil
}

// HookTest is the outcome of running a hook against a fake write.
type HookTest struct {
	Accepted   bool           `json:"accepted"`
	Status     int            `json:"status"`
	Error      string         `json:"error,omitempty"`
	New        map[string]any `json:"new"`
	Logs       []string       `json:"logs"`
	DurationMS float64        `json:"duration_ms"`

	// Scope holds the conditions a before_select hook set.
	Scope [][]tidepool.Cond `json:"scope,omitempty"`
}

// TestHook runs fn's Hook for a fake write in a transaction that is rolled
// back, so whatever the hook writes is discarded.
func (rt *Runtime) TestHook(ctx context.Context, project *models.Project, fn models.Function, event, table string, newRow, oldRow map[string]any, user tidepool.User) (HookTest, error) {
	state, err := rt.state(ctx, project.Ref)
	if err != nil {
		return HookTest{}, err
	}
	pdb, err := rt.turso.Open(ctx, project.Ref)
	if err != nil {
		return HookTest{}, err
	}
	phase, op, _ := strings.Cut(event, "_")
	if (op == "delete" && phase == "before") || op == "select" {
		newRow = nil
	} else if newRow == nil {
		newRow = map[string]any{}
	}
	write := sdkWrite(phase, op, table, newRow, oldRow, tursodb.Actor{Role: user.Role, UserID: user.ID, Claims: user.Claims, Source: "test"})
	write.User = user

	var res Result
	err = pdb.DryRun(ctx, func(ctx context.Context, tx *sql.Tx) error {
		res = rt.invoke(ctx, invocation{state: state, fn: fn, trigger: "test", entry: entryHook, timeout: HookTimeout, user: write.User, tx: tx, write: write})
		return nil
	})
	if err != nil {
		return HookTest{}, err
	}
	status := statusOf(res.Err, http.StatusOK)
	rt.record(ctx, fn, "test", res, status)

	out := HookTest{Accepted: res.Err == nil, Status: status, New: write.New, Logs: res.Logs, DurationMS: ms(res.Duration), Scope: write.Scope()}
	if res.Err != nil {
		out.Error = res.Err.Error()
	}
	if out.Logs == nil {
		out.Logs = []string{}
	}
	return out, nil
}

func sdkWrite(phase, op, table string, newRow, oldRow map[string]any, actor tursodb.Actor) *tidepool.Write {
	return &tidepool.Write{
		Phase:  phase,
		Op:     op,
		Table:  table,
		New:    newRow,
		Old:    oldRow,
		User:   tidepool.User{Role: actor.Role, ID: actor.UserID, Email: claim(actor.Claims, "email"), Claims: actor.Claims},
		Source: actor.Source,
	}
}

func rejection(fn models.Function, event string, err error) error {
	var e *tidepool.Error
	if errors.As(err, &e) {
		return &tursodb.RejectedError{Status: e.Status, Message: e.Message, Function: fn.Slug, Event: event}
	}
	return &tursodb.RejectedError{Status: http.StatusUnprocessableEntity, Message: fmt.Sprintf("hook %s: %v", fn.Slug, err), Function: fn.Slug, Event: event}
}

func statusOf(err error, ok int) int {
	if err == nil {
		return ok
	}
	var e *tidepool.Error
	if errors.As(err, &e) {
		return e.Status
	}
	return http.StatusInternalServerError
}

func drain(ch <-chan tursodb.Change) []tursodb.Change {
	var out []tursodb.Change
	for {
		select {
		case c, ok := <-ch:
			if !ok {
				return out
			}
			out = append(out, c)
		default:
			return out
		}
	}
}

func claim(claims map[string]any, name string) string {
	s, _ := claims[name].(string)
	return s
}
