package functions

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"app/functions/tidepool"
	"app/models"
	"app/tursodb"
)

// Events a function hook may attach to.
var Events = []string{"before_insert", "before_update", "before_delete", "after_insert", "after_update", "after_delete"}

// BeforeWrite is the tursodb write hook. It runs the enabled before_* hooks
// for the write's table inside its transaction; a hook's error rejects the
// write and its changes to w.New are written.
func (rt *Runtime) BeforeWrite(ctx context.Context, w *tursodb.Write) error {
	state, err := rt.state(ctx, w.Project)
	if err != nil || state == nil {
		return err
	}

	event := "before_" + w.Op
	for _, fn := range state.hooked(w.Table.Name, event) {
		write := sdkWrite(w.Op, w.Table.Name, w.New, w.Old, w.Actor)
		res := rt.invoke(ctx, invocation{state: state, fn: fn, trigger: event, entry: entryHook, timeout: HookTimeout, user: write.User, tx: w.Tx, write: write})
		rt.record(ctx, fn, event, res, statusOf(res.Err, http.StatusOK))
		if res.Err != nil {
			return rejection(fn, res.Err)
		}
		if w.Op != "delete" {
			w.New = write.New
		}
	}
	return nil
}

// RunAfterHooks runs the after_* hooks for the changes committed since the
// last run. The server calls it from a tick.
func (rt *Runtime) RunAfterHooks(ctx context.Context) error {
	type job struct {
		inv invocation
		res Result
	}
	var jobs []*job

	for _, c := range drain(rt.after) {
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
		event := "after_" + op
		for _, fn := range state.hooked(c.Table, event) {
			write := sdkWrite(op, c.Table, c.Record, c.OldRecord, tursodb.Actor{Role: models.RoleService, Source: c.Source})
			jobs = append(jobs, &job{inv: invocation{state: state, fn: fn, trigger: event, entry: entryHook, timeout: HookTimeout, user: write.User, write: write}})
		}
	}

	var wg sync.WaitGroup
	limit := make(chan struct{}, afterWorker)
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
}

// TestHook runs fn's Hook for a fake write. SQL it runs happens in a
// transaction that is rolled back.
func (rt *Runtime) TestHook(ctx context.Context, project *models.Project, fn models.Function, event, table string, newRow, oldRow map[string]any) (HookTest, error) {
	state, err := rt.state(ctx, project.Ref)
	if err != nil {
		return HookTest{}, err
	}
	pdb, err := rt.turso.Open(ctx, project.Ref)
	if err != nil {
		return HookTest{}, err
	}
	tx, err := pdb.SQL.BeginTx(ctx, nil)
	if err != nil {
		return HookTest{}, err
	}
	defer tx.Rollback()

	op := strings.TrimPrefix(strings.TrimPrefix(event, "before_"), "after_")
	if op == "delete" {
		newRow = nil
	} else if newRow == nil {
		newRow = map[string]any{}
	}
	write := sdkWrite(op, table, newRow, oldRow, tursodb.Actor{Role: models.RoleService, Source: "test"})
	res := rt.invoke(ctx, invocation{state: state, fn: fn, trigger: "test", entry: entryHook, timeout: HookTimeout, user: write.User, tx: tx, write: write})
	status := statusOf(res.Err, http.StatusOK)
	rt.record(ctx, fn, "test", res, status)

	out := HookTest{Accepted: res.Err == nil, Status: status, New: write.New, Logs: res.Logs, DurationMS: ms(res.Duration)}
	if res.Err != nil {
		out.Error = res.Err.Error()
	}
	if out.Logs == nil {
		out.Logs = []string{}
	}
	return out, nil
}

func sdkWrite(op, table string, newRow, oldRow map[string]any, actor tursodb.Actor) *tidepool.Write {
	return &tidepool.Write{
		Op:     op,
		Table:  table,
		New:    newRow,
		Old:    oldRow,
		User:   tidepool.User{Role: actor.Role, ID: actor.UserID, Email: claim(actor.Claims, "email"), Claims: actor.Claims},
		Source: actor.Source,
	}
}

func rejection(fn models.Function, err error) error {
	var e *tidepool.Error
	if errors.As(err, &e) {
		return &tursodb.RejectedError{Status: e.Status, Message: e.Message}
	}
	return &tursodb.RejectedError{Status: http.StatusUnprocessableEntity, Message: fmt.Sprintf("hook %s: %v", fn.Slug, err)}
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
