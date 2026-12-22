package functions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/functions/tidepool"
	"app/models"
	"app/tursodb"
)

const (
	MaxJobPayload  = 64 << 10
	MaxPendingJobs = 10000
	MaxSchedules   = 10
	MaxJobDelay    = 365 * 24 * time.Hour
	// MaxJobsPerWrite caps the jobs a write's hooks queue, which wait in
	// memory until it commits.
	MaxJobsPerWrite = 1000

	jobAttempts = 3
	jobWorkers  = 8
	// jobsPerProject is how many of a server's workers one project's jobs
	// may hold, so a project with a long queue can't starve the others.
	jobsPerProject = jobWorkers / 2
	keepFailedJobs = 100
	jobRetryBase   = 10 * time.Second
	scheduleCatch  = 5 * time.Minute
)

var jobPattern = regexp.MustCompile(`(?m)^func\s+Job\s*\(`)

// QueueInput queues a job from the API: payload is any JSON value.
type QueueInput struct {
	Payload      json.RawMessage `json:"payload"`
	DelaySeconds int             `json:"delay_seconds"`
}

// Enqueue queues a job for fn's Job right away.
func (rt *Runtime) Enqueue(ctx context.Context, project *models.Project, fn models.Function, in QueueInput) (models.FunctionJob, error) {
	if in.DelaySeconds < 0 || in.DelaySeconds > int(MaxJobDelay/time.Second) {
		return models.FunctionJob{}, fmt.Errorf("%w: delay_seconds must be between 0 and %d (a year)", tursodb.ErrInvalid, int(MaxJobDelay/time.Second))
	}
	payload := []byte(in.Payload)
	if len(payload) == 0 {
		payload = []byte("null")
	}
	if !json.Valid(payload) {
		return models.FunctionJob{}, fmt.Errorf("%w: payload must be JSON", tursodb.ErrInvalid)
	}
	job, err := rt.newJob(ctx, fn, payload, time.Duration(in.DelaySeconds)*time.Second, 0)
	if err != nil {
		return job, fmt.Errorf("%w: %w", tursodb.ErrInvalid, err)
	}
	return job, model.Create(ctx, &job)
}

// queue is ctx.Queue: it queues a job for the function slug of the calling
// function's project, once the write the caller runs in commits.
func (rt *Runtime) queue(ctx context.Context, state *projectState, slug string, payload any, delay time.Duration) error {
	fn, ok := state.function(slug)
	if !ok {
		return fmt.Errorf("cannot queue a job: function %q does not exist in this project", slug)
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("cannot queue a job: the payload does not encode as JSON: %w", err)
	}
	staged := tursodb.AfterCommitCount(ctx)
	if staged >= MaxJobsPerWrite {
		return fmt.Errorf("cannot queue a job: a write's hooks may queue at most %d jobs", MaxJobsPerWrite)
	}
	job, err := rt.newJob(ctx, fn, data, max(delay, 0), staged)
	if err != nil {
		return fmt.Errorf("cannot queue a job: %w", err)
	}
	tursodb.AfterCommit(ctx, func() {
		if rt.testbed != nil {
			rt.testbed.queued(fn, job)
			return
		}
		if err := model.Create(context.WithoutCancel(ctx), &job); err != nil {
			laravel.Report(ctx, fmt.Errorf("queueing a job for function %s: %w", fn.Slug, err))
		}
	})
	return nil
}

// newJob checks a job before it is stored; staged jobs are queued by the
// same write but not stored yet.
func (rt *Runtime) newJob(ctx context.Context, fn models.Function, payload []byte, delay time.Duration, staged int) (models.FunctionJob, error) {
	job := models.FunctionJob{
		ProjectID:   fn.ProjectID,
		FunctionID:  fn.ID,
		Payload:     db.NewJSON(json.RawMessage(payload)),
		Status:      models.JobPending,
		MaxAttempts: jobAttempts,
		RunAt:       date.Now(ctx).Add(delay),
	}
	if delay > MaxJobDelay {
		return job, fmt.Errorf("the delay is %s, over the limit of a year", delay)
	}
	if len(payload) > MaxJobPayload {
		return job, fmt.Errorf("the payload is %d bytes, over the limit of 64 KiB; store large data in a table and queue its id", len(payload))
	}
	if !jobPattern.MatchString(fn.Source) {
		return job, fmt.Errorf("function %s has no func Job(ctx *tidepool.Context, job *tidepool.Job) error", fn.Slug)
	}
	if rt.testbed != nil {
		return job, nil
	}
	pending, err := model.Query[models.FunctionJob]().WhereEq("project_id", fn.ProjectID).WhereEq("status", models.JobPending).Count(ctx)
	if err != nil {
		return job, err
	}
	if pending+staged >= MaxPendingJobs {
		return job, fmt.Errorf("the project already has %d pending jobs", MaxPendingJobs)
	}
	return job, nil
}

// RunJobs starts the due jobs in the background, as many as there are free
// workers, after putting back jobs whose worker died. The server calls it
// from a tick; WaitJobs waits for the started jobs.
func (rt *Runtime) RunJobs(ctx context.Context) error {
	now := date.Now(ctx)
	// A job whose worker died during its last attempt has used them all up:
	// it might be what kills the worker.
	stale := func() *model.Builder[models.FunctionJob] {
		return model.Query[models.FunctionJob]().
			WhereEq("status", models.JobRunning).
			WhereLt("started_at", now.Add(-JobTimeout-time.Minute))
	}
	_, err := stale().WhereColumn("attempts", ">=", "max_attempts").
		Update(ctx, db.Values{"status": models.JobFailed, "started_at": nil, "last_error": "the server stopped during the job's last attempt"})
	if err != nil {
		return err
	}
	if _, err := stale().Update(ctx, db.Values{"status": models.JobPending, "started_at": nil}); err != nil {
		return err
	}

	ctx = context.WithoutCancel(ctx)
	var busy []int64
	for {
		rt.mu.Lock()
		free := jobWorkers - rt.runningJobs
		for id, n := range rt.projectJobs {
			if n >= jobsPerProject && !slices.Contains(busy, id) {
				busy = append(busy, id)
			}
		}
		rt.mu.Unlock()
		if free <= 0 {
			return nil
		}
		q := model.Query[models.FunctionJob]().
			WhereEq("status", models.JobPending).
			WhereLe("run_at", now)
		if len(busy) > 0 {
			q = q.WhereNotIn("project_id", busy)
		}
		due, err := q.OrderBy("run_at").OrderBy("id").Limit(free).Get(ctx)
		if err != nil {
			return err
		}

		// A project that reaches its share here leaves the rest of its jobs
		// for later: look again without it, so the free workers go to the
		// projects queued behind it.
		full := false
		for _, job := range due {
			if !rt.reserveWorker(job.ProjectID) {
				full = true
				continue
			}
			claimed, err := model.Query[models.FunctionJob]().
				WhereEq("id", job.ID).
				WhereEq("status", models.JobPending).
				WhereEq("attempts", job.Attempts).
				Update(ctx, db.Values{"status": models.JobRunning, "started_at": now, "attempts": db.Raw("attempts + 1")})
			if err != nil || claimed == 0 {
				rt.releaseWorker(job.ProjectID)
				if err != nil {
					return err
				}
				continue
			}
			job.Status, job.StartedAt, job.Attempts = models.JobRunning, &now, job.Attempts+1

			go func() {
				defer rt.releaseWorker(job.ProjectID)
				rt.runJob(db.Concurrent(ctx), job)
			}()
		}
		if !full {
			return nil
		}
	}
}

// reserveWorker takes one of the free workers for a job of project, unless
// the project already holds its share.
func (rt *Runtime) reserveWorker(project int64) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.runningJobs >= jobWorkers || rt.projectJobs[project] >= jobsPerProject {
		return false
	}
	if rt.projectJobs == nil {
		rt.projectJobs = map[int64]int{}
	}
	rt.runningJobs++
	rt.projectJobs[project]++
	return true
}

func (rt *Runtime) releaseWorker(project int64) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.runningJobs--
	if rt.projectJobs[project]--; rt.projectJobs[project] <= 0 {
		delete(rt.projectJobs, project)
	}
}

// WaitJobs waits until the jobs RunJobs started have finished, or ctx
// ends. The server calls it when it stops, so that a deploy lets running
// jobs finish instead of using up one of their attempts.
func (rt *Runtime) WaitJobs(ctx context.Context) error {
	for {
		rt.mu.Lock()
		running := rt.runningJobs
		rt.mu.Unlock()
		if running == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func (rt *Runtime) runJob(ctx context.Context, job models.FunctionJob) {
	fn, res, err := rt.execute(ctx, job)
	if err != nil {
		laravel.Report(ctx, fmt.Errorf("running job %d: %w", job.ID, err))
		res = Result{Err: err}
	}

	trigger := "job"
	if job.Schedule != "" {
		trigger = "cron"
	}
	if res.Err == nil {
		res.Message = fmt.Sprintf("job #%d ok", job.ID)
		if fn.ID != 0 {
			rt.record(ctx, fn, trigger, res, http.StatusOK)
		}
		if err := finishJob(ctx, job); err != nil {
			laravel.Report(ctx, err)
		}
		return
	}

	values := db.Values{"last_error": res.Err.Error(), "started_at": nil}
	var outcome string
	if job.Attempts >= job.MaxAttempts {
		values["status"] = models.JobFailed
		outcome = fmt.Sprintf("failed permanently after %d attempts", job.Attempts)
	} else {
		backoff := jobRetryBase * time.Duration(job.Attempts*job.Attempts)
		values["status"] = models.JobPending
		values["run_at"] = date.Now(ctx).Add(backoff)
		outcome = fmt.Sprintf("attempt %d/%d, retrying in %s", job.Attempts, job.MaxAttempts, backoff)
	}
	if fn.ID != 0 {
		res.Err = fmt.Errorf("job #%d %s: %w", job.ID, outcome, res.Err)
		rt.record(ctx, fn, trigger, res, statusOf(res.Err, http.StatusOK))
	}
	if _, err := attempt(job).Update(ctx, values); err != nil {
		laravel.Report(ctx, err)
		return
	}
	if values["status"] == models.JobFailed {
		trimFailedJobs(ctx, job.ProjectID)
	}
}

// attempt selects the job only while it is still in the attempt this
// worker claimed: once the attempt is put back as stale and claimed again,
// the newer attempt's outcome is the one that counts.
func attempt(job models.FunctionJob) *model.Builder[models.FunctionJob] {
	return model.Query[models.FunctionJob]().
		WhereEq("id", job.ID).
		WhereEq("status", models.JobRunning).
		WhereEq("attempts", job.Attempts)
}

// finishJob removes a successful job. A schedule firing's row stays behind
// as done for a while, so that no server (or a restart) queues it again.
func finishJob(ctx context.Context, job models.FunctionJob) error {
	q := attempt(job)
	if job.UniqueKey == nil {
		_, err := q.Delete(ctx)
		return err
	}
	_, err := q.Update(ctx, db.Values{"status": models.JobDone, "started_at": nil, "last_error": nil})
	return err
}

// execute runs a job's function. A function that is disabled or gone
// fails the attempt like an error in Job would.
func (rt *Runtime) execute(ctx context.Context, job models.FunctionJob) (models.Function, Result, error) {
	project, err := model.Query[models.Project]().WhereEq("id", job.ProjectID).First(ctx)
	if err != nil {
		return models.Function{}, Result{}, err
	}
	state, err := rt.state(ctx, project.Ref)
	if err != nil {
		return models.Function{}, Result{}, err
	}
	if state == nil {
		return models.Function{}, Result{}, errors.New("the job's project is gone")
	}
	i := slices.IndexFunc(state.functions, func(fn models.Function) bool { return fn.ID == job.FunctionID })
	if i < 0 {
		return models.Function{}, Result{Err: errors.New("the job's function no longer exists")}, nil
	}
	fn := state.functions[i]
	if !fn.Enabled {
		return fn, Result{Err: fmt.Errorf("function %s is disabled; enable it to run its jobs", fn.Slug)}, nil
	}

	payload := job.Payload.V
	if len(payload) == 0 {
		payload = json.RawMessage("null")
	}
	sdkJob := &tidepool.Job{
		ID:          job.ID,
		Function:    fn.Slug,
		Schedule:    job.Schedule,
		Payload:     payload,
		Attempt:     int(job.Attempts),
		MaxAttempts: int(job.MaxAttempts),
		QueuedAt:    job.CreatedAt,
	}
	user := tidepool.User{Role: models.RoleService}
	res := rt.invoke(ctx, invocation{state: state, fn: fn, trigger: "job", entry: entryJob, timeout: JobTimeout, user: user, job: sdkJob})
	return fn, res, nil
}

func trimFailedJobs(ctx context.Context, projectID int64) {
	ids, err := model.Query[models.FunctionJob]().WhereEq("project_id", projectID).WhereEq("status", models.JobFailed).
		OrderByDesc("id").Offset(keepFailedJobs).Limit(1).Pluck[int64](ctx, "id")
	if err != nil || len(ids) == 0 {
		return
	}
	model.Query[models.FunctionJob]().WhereEq("project_id", projectID).WhereEq("status", models.JobFailed).WhereLe("id", ids[0]).Delete(ctx)
}

// RunSchedules queues a job for every enabled function whose schedule fires
// in a minute that started since the last call, up to a few minutes back
// (after a restart too, for the functions that existed by then). Each firing is queued
// once, however often this runs or however many servers run it. The minutes
// count as done only once all of their firings are queued, so a call that
// fails leaves them to the next one. A project with MaxPendingJobs pending
// jobs skips its firings, like ctx.Queue refuses new jobs.
func (rt *Runtime) RunSchedules(ctx context.Context) error {
	now := date.Now(ctx).UTC().Truncate(time.Minute)
	rt.mu.Lock()
	if rt.lastSchedule.IsZero() {
		rt.lastSchedule = now.Add(-scheduleCatch)
	}
	from := rt.lastSchedule.Add(time.Minute)
	if earliest := now.Add(-scheduleCatch + time.Minute); from.Before(earliest) {
		from = earliest
	}
	rt.mu.Unlock()
	if from.After(now) {
		return nil
	}

	_, err := model.Query[models.FunctionJob]().WhereEq("status", models.JobDone).
		WhereLt("run_at", now.Add(-2*scheduleCatch)).Delete(ctx)
	if err != nil {
		return err
	}
	fns, err := model.Query[models.Function]().WhereEq("enabled", true).WhereNotIn("schedules", []string{"[]", "null"}).Get(ctx)
	if err != nil {
		return err
	}
	full := map[int64]bool{}
	for _, fn := range fns {
		if _, ok := full[fn.ProjectID]; !ok {
			pending, err := model.Query[models.FunctionJob]().WhereEq("project_id", fn.ProjectID).WhereEq("status", models.JobPending).Count(ctx)
			if err != nil {
				return err
			}
			full[fn.ProjectID] = pending >= MaxPendingJobs
		}
		if full[fn.ProjectID] {
			continue
		}
		for _, expr := range fn.Schedules.V {
			s, err := ParseSchedule(expr)
			if err != nil {
				continue
			}
			for minute := from; !minute.After(now); minute = minute.Add(time.Minute) {
				if s.Matches(minute) && !minute.Before(fn.CreatedAt.Truncate(time.Minute)) {
					if err := queueFiring(ctx, fn, s, minute); err != nil {
						return err
					}
				}
			}
		}
	}

	rt.mu.Lock()
	if now.After(rt.lastSchedule) {
		rt.lastSchedule = now
	}
	rt.mu.Unlock()
	return nil
}

func queueFiring(ctx context.Context, fn models.Function, s Schedule, minute time.Time) error {
	at := date.Now(ctx)
	_, err := db.Table("function_jobs").InsertOrIgnore(ctx, db.Values{
		"project_id":   fn.ProjectID,
		"function_id":  fn.ID,
		"schedule":     s.Expr,
		"payload":      "null",
		"status":       models.JobPending,
		"attempts":     0,
		"max_attempts": jobAttempts,
		"run_at":       minute,
		"unique_key":   fmt.Sprintf("cron:%s:%d", s.Expr, minute.Unix()),
		"created_at":   at,
		"updated_at":   at,
	})
	return err
}

// JobFilter narrows Jobs: Function is a slug, Status one of pending,
// running and failed ("" for all).
type JobFilter struct {
	Function string
	Status   string
	Limit    int
}

// JobView is a job with its function's slug.
type JobView struct {
	models.FunctionJob
	Function string `json:"function"`
}

// Jobs lists a project's queued, running and failed jobs, newest first.
func Jobs(ctx context.Context, project *models.Project, f JobFilter) ([]JobView, error) {
	if f.Status != "" && !slices.Contains([]string{models.JobPending, models.JobRunning, models.JobFailed}, f.Status) {
		return nil, fmt.Errorf("%w: status must be pending, running or failed", tursodb.ErrInvalid)
	}
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	fns, err := List(ctx, project)
	if err != nil {
		return nil, err
	}
	slugs := map[int64]string{}
	for _, fn := range fns {
		slugs[fn.ID] = fn.Slug
	}

	q := model.Query[models.FunctionJob]().WhereEq("project_id", project.ID).WhereNe("status", models.JobDone)
	if f.Function != "" {
		fn, err := Find(ctx, project, f.Function)
		if err != nil {
			return nil, err
		}
		q = q.WhereEq("function_id", fn.ID)
	}
	if f.Status != "" {
		q = q.WhereEq("status", f.Status)
	}
	jobs, err := q.OrderByDesc("id").Limit(f.Limit).Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]JobView, len(jobs))
	for i, job := range jobs {
		out[i] = JobView{FunctionJob: job, Function: slugs[job.FunctionID]}
	}
	return out, nil
}

// FindJob returns a project's job id.
func FindJob(ctx context.Context, project *models.Project, id int64) (models.FunctionJob, error) {
	job, err := model.Query[models.FunctionJob]().WhereEq("project_id", project.ID).WhereEq("id", id).WhereNe("status", models.JobDone).First(ctx)
	if errors.As(err, new(*db.NotFoundError)) {
		return job, fmt.Errorf("%w: job %d does not exist", tursodb.ErrNotFound, id)
	}
	return job, err
}

// RetryJob queues a failed job again with fresh attempts.
func RetryJob(ctx context.Context, job models.FunctionJob) (models.FunctionJob, error) {
	if job.Status != models.JobFailed {
		return job, fmt.Errorf("%w: only failed jobs can be retried; job %d is %s", tursodb.ErrInvalid, job.ID, job.Status)
	}
	job.Status, job.Attempts, job.RunAt, job.StartedAt = models.JobPending, 0, date.Now(ctx), nil
	return job, model.Save(ctx, &job)
}

// DeleteJob removes a job. A running job finishes its current attempt.
func DeleteJob(ctx context.Context, job models.FunctionJob) error {
	return model.Delete(ctx, &job)
}

// ScheduleView is one schedule of a project's functions.
type ScheduleView struct {
	Function string     `json:"function"`
	Schedule string     `json:"schedule"`
	Enabled  bool       `json:"enabled"`
	NextRun  *time.Time `json:"next_run"`
}

// Schedules lists every schedule of a project's functions by function.
func Schedules(ctx context.Context, project *models.Project) ([]ScheduleView, error) {
	fns, err := List(ctx, project)
	if err != nil {
		return nil, err
	}
	out := []ScheduleView{}
	now := date.Now(ctx)
	for _, fn := range fns {
		for _, expr := range fn.Schedules.V {
			view := ScheduleView{Function: fn.Slug, Schedule: expr, Enabled: fn.Enabled}
			if s, err := ParseSchedule(expr); err == nil && fn.Enabled {
				if next, ok := s.Next(now); ok {
					view.NextRun = &next
				}
			}
			out = append(out, view)
		}
	}
	return out, nil
}

// NextRun is when fn's schedules fire next, nil when it has none or is
// disabled.
func NextRun(fn models.Function) *time.Time {
	if !fn.Enabled {
		return nil
	}
	var next *time.Time
	now := time.Now()
	for _, expr := range fn.Schedules.V {
		s, err := ParseSchedule(expr)
		if err != nil {
			continue
		}
		if t, ok := s.Next(now); ok && (next == nil || t.Before(*next)) {
			next = &t
		}
	}
	return next
}

// JobTest is the outcome of running a function's Job once from a test.
type JobTest struct {
	Ok         bool     `json:"ok"`
	Error      string   `json:"error,omitempty"`
	Logs       []string `json:"logs"`
	DurationMS float64  `json:"duration_ms"`
}

// TestJob runs fn's Job once with payload, as if schedule queued it when
// set: synchronously, without queueing or retrying.
func (rt *Runtime) TestJob(ctx context.Context, project *models.Project, fn models.Function, payload json.RawMessage, schedule string) (JobTest, error) {
	state, err := rt.state(ctx, project.Ref)
	if err != nil {
		return JobTest{}, err
	}
	if state == nil {
		return JobTest{}, ErrNotFound
	}
	if len(payload) == 0 || schedule != "" {
		payload = json.RawMessage("null")
	}
	if !json.Valid(payload) {
		return JobTest{}, fmt.Errorf("%w: job must be JSON", tursodb.ErrInvalid)
	}
	job := &tidepool.Job{Function: fn.Slug, Schedule: schedule, Payload: payload, Attempt: 1, MaxAttempts: 1, QueuedAt: date.Now(ctx)}
	res := rt.invoke(ctx, invocation{state: state, fn: fn, trigger: "test", entry: entryJob, timeout: JobTimeout, user: tidepool.User{Role: models.RoleService}, job: job})
	rt.record(ctx, fn, "test", res, statusOf(res.Err, http.StatusOK))

	out := JobTest{Ok: res.Err == nil, Logs: res.Logs, DurationMS: ms(res.Duration)}
	if res.Err != nil {
		out.Error = res.Err.Error()
	}
	if out.Logs == nil {
		out.Logs = []string{}
	}
	return out, nil
}
