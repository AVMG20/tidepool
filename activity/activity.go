// Package activity is a project's activity log: failed client API requests,
// function invocations, job and schedule runs, and webhook deliveries, merged
// newest first.
package activity

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/tursodb"
)

// Sources and levels of entries.
const (
	SourceAPI      = "api"
	SourceFunction = "function"
	SourceJob      = "job"
	SourceWebhook  = "webhook"

	LevelOK    = "ok"
	LevelError = "error"
)

var jobTriggers = []string{"job", "cron"}

// Filter narrows List. Source is "" for all or one of api, function, job and
// webhook; Level "" for all, "ok" or "error". Before is the ID of the last
// entry of the previous page.
type Filter struct {
	Source string
	Level  string
	Limit  int
	Before string
}

// Entry is one line of the activity log. ID is opaque ("req-1", "fn-2",
// "wh-3") and pages with Filter.Before. Trigger is the function's trigger
// (http, a hook event, job, cron, test), the webhook's event, or the API
// surface (rest, auth, storage, functions) of a failed request.
type Entry struct {
	ID         string    `json:"id"`
	Source     string    `json:"source"`
	Level      string    `json:"level"`
	Title      string    `json:"title"`
	Detail     string    `json:"detail"`
	Status     int       `json:"status"`
	DurationMS float64   `json:"duration_ms"`
	Function   string    `json:"function,omitempty"`
	Trigger    string    `json:"trigger,omitempty"`
	At         time.Time `json:"at"`
	Link       string    `json:"link,omitempty"`
}

// List returns a project's activity, newest first.
func List(ctx context.Context, project *models.Project, f Filter) ([]Entry, error) {
	if err := validate(f.Source, f.Level); err != nil {
		return nil, err
	}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	var cur *cursor
	if f.Before != "" {
		c, err := findCursor(ctx, project, f.Before)
		if err != nil {
			return nil, err
		}
		cur = &c
	}

	var out []Entry
	wants := func(source string) bool { return f.Source == "" || f.Source == source }
	if wants(SourceAPI) && f.Level != LevelOK {
		entries, err := requests(ctx, project, f.Limit, cur)
		if err != nil {
			return nil, err
		}
		out = append(out, entries...)
	}
	if wants(SourceFunction) || wants(SourceJob) {
		entries, err := invocations(ctx, project, f, cur)
		if err != nil {
			return nil, err
		}
		out = append(out, entries...)
	}
	if wants(SourceWebhook) {
		entries, err := deliveries(ctx, project, f, cur)
		if err != nil {
			return nil, err
		}
		out = append(out, entries...)
	}

	slices.SortFunc(out, func(a, b Entry) int {
		return cmp.Or(b.At.Compare(a.At), keyOf(b.ID).compare(keyOf(a.ID)))
	})
	if len(out) > f.Limit {
		out = out[:f.Limit]
	}
	if out == nil {
		out = []Entry{}
	}
	return out, nil
}

func validate(source, level string) error {
	if source != "" && !slices.Contains([]string{SourceAPI, SourceFunction, SourceJob, SourceWebhook}, source) {
		return fmt.Errorf("%w: source must be api, function, job or webhook", tursodb.ErrInvalid)
	}
	if level != "" && level != LevelOK && level != LevelError {
		return fmt.Errorf("%w: level must be ok or error", tursodb.ErrInvalid)
	}
	return nil
}

func requests(ctx context.Context, project *models.Project, limit int, cur *cursor) ([]Entry, error) {
	q := model.Query[models.RequestLog]().WhereEq("project_id", project.ID)
	rows, err := page(q, cur, kindRequest).Limit(limit).Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, len(rows))
	for i, r := range rows {
		out[i] = Entry{
			ID:         kindRequest + "-" + strconv.FormatInt(r.ID, 10),
			Source:     SourceAPI,
			Level:      LevelError,
			Title:      r.Method + " " + r.Path,
			Detail:     r.Message,
			Status:     int(r.Status),
			DurationMS: r.DurationMS,
			Trigger:    r.Surface,
			At:         r.CreatedAt,
		}
	}
	return out, nil
}

// invocations are the function_logs rows that close an invocation; the
// ctx.Log lines ("log" level) are left out.
func invocations(ctx context.Context, project *models.Project, f Filter, cur *cursor) ([]Entry, error) {
	q := model.Query[models.FunctionLog]().WhereEq("project_id", project.ID)
	switch f.Level {
	case LevelOK:
		q = q.WhereEq("level", "info")
	case LevelError:
		q = q.WhereEq("level", "error")
	default:
		q = q.WhereIn("level", []string{"info", "error"})
	}
	switch f.Source {
	case SourceFunction:
		q = q.WhereNotIn("trigger", jobTriggers)
	case SourceJob:
		q = q.WhereIn("trigger", jobTriggers)
	}
	rows, err := page(q, cur, kindFunction).Limit(f.Limit).Get(ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	slugs, err := db.Table("functions").WhereEq("project_id", project.ID).Get[struct {
		ID   int64
		Slug string
	}](ctx)
	if err != nil {
		return nil, err
	}
	slugOf := map[int64]string{}
	for _, s := range slugs {
		slugOf[s.ID] = s.Slug
	}

	out := make([]Entry, len(rows))
	for i, r := range rows {
		slug := slugOf[r.FunctionID]
		e := Entry{
			ID:         kindFunction + "-" + strconv.FormatInt(r.ID, 10),
			Source:     SourceFunction,
			Level:      LevelOK,
			Title:      strings.TrimSpace(slug + " " + r.Trigger),
			Detail:     r.Message,
			Status:     int(r.Status),
			DurationMS: r.DurationMS,
			Function:   slug,
			Trigger:    r.Trigger,
			At:         r.CreatedAt,
		}
		if slices.Contains(jobTriggers, r.Trigger) {
			e.Source = SourceJob
		}
		if r.Level == "error" {
			e.Level = LevelError
		}
		if slug != "" {
			e.Link = "/project/" + project.Ref + "/functions/" + slug
		}
		out[i] = e
	}
	return out, nil
}

func deliveries(ctx context.Context, project *models.Project, f Filter, cur *cursor) ([]Entry, error) {
	q := model.Query[models.WebhookDelivery]().WhereEq("project_id", project.ID)
	switch f.Level {
	case LevelOK:
		q = q.WhereNull("error")
	case LevelError:
		q = q.WhereNotNull("error")
	}
	rows, err := page(q, cur, kindWebhook).Limit(f.Limit).Get(ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	hooks, err := db.Table("webhooks").WhereEq("project_id", project.ID).Get[struct {
		ID   int64
		Name string
	}](ctx)
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	for _, h := range hooks {
		names[h.ID] = h.Name
	}

	out := make([]Entry, len(rows))
	for i, d := range rows {
		e := Entry{
			ID:         kindWebhook + "-" + strconv.FormatInt(d.ID, 10),
			Source:     SourceWebhook,
			Level:      LevelOK,
			Title:      strings.TrimSpace(cmp.Or(names[d.WebhookID], "deleted webhook") + " " + d.Event),
			Detail:     fmt.Sprintf("attempt %d delivered", d.Attempt),
			DurationMS: d.DurationMS,
			Trigger:    d.Event,
			At:         d.CreatedAt,
			Link:       "/project/" + project.Ref + "/webhooks",
		}
		if d.StatusCode != nil {
			e.Status = int(*d.StatusCode)
		}
		if d.Error != nil {
			e.Level = LevelError
			e.Detail = fmt.Sprintf("attempt %d: %s", d.Attempt, *d.Error)
		}
		out[i] = e
	}
	return out, nil
}

// Counts are a source's successes and failures.
type Counts struct {
	OK    int `json:"ok"`
	Error int `json:"error"`
}

// Totals count a project's activity since a time. Only failed API requests
// are recorded, so API.OK is always 0. PendingJobs (pending or running) and
// FailedJobs are the current queue, whatever their age.
type Totals struct {
	API         Counts `json:"api"`
	Function    Counts `json:"function"`
	Job         Counts `json:"job"`
	Webhook     Counts `json:"webhook"`
	PendingJobs int    `json:"pending_jobs"`
	FailedJobs  int    `json:"failed_jobs"`
}

type counter interface {
	Count(ctx context.Context) (int, error)
}

// Summary counts a project's activity since since.
func Summary(ctx context.Context, project *models.Project, since time.Time) (Totals, error) {
	var s Totals
	var err error
	count := func(n *int, q counter) {
		if err == nil {
			*n, err = q.Count(ctx)
		}
	}

	count(&s.API.Error, model.Query[models.RequestLog]().WhereEq("project_id", project.ID).WhereGe("created_at", since))

	logs := func() *model.Builder[models.FunctionLog] {
		return model.Query[models.FunctionLog]().WhereEq("project_id", project.ID).WhereGe("created_at", since)
	}
	count(&s.Function.OK, logs().WhereEq("level", "info").WhereNotIn("trigger", jobTriggers))
	count(&s.Function.Error, logs().WhereEq("level", "error").WhereNotIn("trigger", jobTriggers))
	count(&s.Job.OK, logs().WhereEq("level", "info").WhereIn("trigger", jobTriggers))
	count(&s.Job.Error, logs().WhereEq("level", "error").WhereIn("trigger", jobTriggers))

	hooks := func() *model.Builder[models.WebhookDelivery] {
		return model.Query[models.WebhookDelivery]().WhereEq("project_id", project.ID).WhereGe("created_at", since)
	}
	count(&s.Webhook.OK, hooks().WhereNull("error"))
	count(&s.Webhook.Error, hooks().WhereNotNull("error"))

	jobs := func() *model.Builder[models.FunctionJob] {
		return model.Query[models.FunctionJob]().WhereEq("project_id", project.ID)
	}
	count(&s.PendingJobs, jobs().WhereIn("status", []string{models.JobPending, models.JobRunning}))
	count(&s.FailedJobs, jobs().WhereEq("status", models.JobFailed))
	return s, err
}

// Entries sort by time, then by kind and id, all descending; a cursor is
// the position of the last entry of a page in that order.
const (
	kindWebhook  = "wh"
	kindFunction = "fn"
	kindRequest  = "req"
)

var kindRank = map[string]int{kindWebhook: 0, kindFunction: 1, kindRequest: 2}

type key struct {
	kind string
	id   int64
}

func keyOf(id string) key {
	kind, n, _ := strings.Cut(id, "-")
	v, _ := strconv.ParseInt(n, 10, 64)
	return key{kind, v}
}

func (k key) compare(o key) int {
	return cmp.Or(cmp.Compare(kindRank[k.kind], kindRank[o.kind]), cmp.Compare(k.id, o.id))
}

type cursor struct {
	at time.Time
	key
}

func findCursor(ctx context.Context, project *models.Project, id string) (cursor, error) {
	k := keyOf(id)
	table := map[string]string{kindRequest: "request_logs", kindFunction: "function_logs", kindWebhook: "webhook_deliveries"}[k.kind]
	if table == "" || k.id <= 0 {
		return cursor{}, fmt.Errorf("%w: before must be the id of an entry, such as fn-12", tursodb.ErrInvalid)
	}
	at, err := db.Table(table).WhereEq("project_id", project.ID).WhereEq("id", k.id).Value[time.Time](ctx, "created_at")
	if errors.As(err, new(*db.NotFoundError)) {
		return cursor{}, fmt.Errorf("%w: entry %s is gone; start from the newest entries", tursodb.ErrInvalid, id)
	}
	return cursor{at: at, key: k}, err
}

// page limits q, a query of the table of kind, to the entries after cur,
// newest first.
func page[T any](q *model.Builder[T], cur *cursor, kind string) *model.Builder[T] {
	q = q.OrderByDesc("created_at").OrderByDesc("id")
	if cur == nil {
		return q
	}
	switch rank := kindRank[kind]; {
	case rank < kindRank[cur.kind]:
		return q.WhereLe("created_at", cur.at)
	case rank > kindRank[cur.kind]:
		return q.WhereLt("created_at", cur.at)
	}
	return q.WhereGroup(func(q *model.Builder[T]) *model.Builder[T] {
		return q.WhereLt("created_at", cur.at).OrWhereGroup(func(q *model.Builder[T]) *model.Builder[T] {
			return q.WhereEq("created_at", cur.at).WhereLt("id", cur.id)
		})
	})
}
