package feature_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/functions"
	"app/models"
	"app/services"
	"app/tursodb"
)

const mailerSource = `package main

import "tidepool"

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	if err := ctx.Queue(ctx.Function, map[string]any{"body": w.New["body"]}); err != nil {
		return err
	}
	if w.New["body"] == "bad" {
		return tidepool.Reject(422, "bad comment")
	}
	return nil
}

func Job(ctx *tidepool.Context, job *tidepool.Job) error {
	var in struct {
		Body string ` + "`json:\"body\"`" + `
	}
	if err := job.JSON(&in); err != nil {
		return err
	}
	ctx.Log("mailing", in.Body, "attempt", job.Attempt, "of", job.MaxAttempts)
	_, err := ctx.DB.Insert("audit", map[string]any{"action": "mailed " + in.Body})
	return err
}
`

const failingJob = `package main

import (
	"errors"

	"tidepool"
)

func Job(ctx *tidepool.Context, job *tidepool.Job) error {
	return errors.New("mailer is down")
}
`

const cronJob = `package main

import "tidepool"

func Job(ctx *tidepool.Context, job *tidepool.Job) error {
	_, err := ctx.DB.Insert("audit", map[string]any{"action": "cron " + job.Schedule + " " + string(job.Payload)})
	return err
}
`

func runJobs(t *testing.T, client *laraveltest.Client) {
	t.Helper()
	rt := services.From(client.Context()).Functions
	if err := rt.RunJobs(client.Context()); err != nil {
		t.Fatal(err)
	}
	if err := rt.WaitJobs(client.Context()); err != nil {
		t.Fatal(err)
	}
}

func jobsOf(t *testing.T, client *laraveltest.Client, f fixture) []functions.JobView {
	t.Helper()
	jobs, err := functions.Jobs(client.Context(), &f.project, functions.JobFilter{})
	if err != nil {
		t.Fatal(err)
	}
	return jobs
}

func auditActions(t *testing.T, client *laraveltest.Client, pdb *tursodb.DB) []string {
	t.Helper()
	rows, _, err := pdb.Select(client.Context(), "audit", tursodb.Query{Order: []tursodb.Order{{Column: "id"}}})
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, r := range rows {
		out = append(out, r["action"].(string))
	}
	return out
}

func TestHooksQueueJobsOnlyWhenTheWriteCommits(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ctx := client.Context()
	pdb := blogTables(t, client, f)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref + "/functions"

	api.PostJSON(base, map[string]any{
		"slug":   "mailer",
		"hooks":  []map[string]string{{"table": "comments", "event": "after_insert"}},
		"source": mailerSource,
	}).AssertCreated().AssertJSONPath("build_error", nil).AssertJSONPath("http", false)

	actor := tursodb.Actor{Role: "service", Source: "rest"}
	if _, err := pdb.Insert(ctx, "comments", []map[string]any{{"post_id": 1, "body": "hello"}}, actor); err != nil {
		t.Fatal(err)
	}
	if _, err := pdb.Insert(ctx, "comments", []map[string]any{{"post_id": 1, "body": "bad"}}, actor); err == nil {
		t.Fatal("the hook should reject the bad comment")
	}
	api.PostJSON(base+"/mailer/invoke", map[string]any{"event": "after_insert", "table": "comments", "new": map[string]any{"body": "dry"}}).
		AssertOK().AssertJSONPath("accepted", true)

	jobs := jobsOf(t, client, f)
	if len(jobs) != 1 || string(jobs[0].Payload.V) != `{"body":"hello"}` || jobs[0].Function != "mailer" || jobs[0].Status != models.JobPending {
		t.Fatalf("only the committed write should queue its job, got %+v", jobs)
	}

	runJobs(t, client)
	if got := auditActions(t, client, pdb); len(got) != 1 || got[0] != "mailed hello" {
		t.Fatalf("the job should run, got %v", got)
	}
	if len(jobsOf(t, client, f)) != 0 {
		t.Fatal("a successful job is removed")
	}
	client.AssertDatabaseHas("function_logs", db.Values{"trigger": "job", "level": "log", "message": "mailing hello attempt 1 of 3"})
	client.AssertDatabaseHas("function_logs", db.Values{"trigger": "job", "level": "info", "message": "job #" + itoa(jobs[0].ID) + " ok"})
}

func TestQueueingChecksTheTargetAndPayload(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ctx := client.Context()
	pdb := blogTables(t, client, f)
	rt := services.From(ctx).Functions

	hello, err := rt.Create(ctx, &f.project, functions.Input{Slug: new("hello")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Enqueue(ctx, &f.project, hello, functions.QueueInput{}); err == nil || !strings.Contains(err.Error(), "has no func Job") {
		t.Fatalf("a function without Job cannot get jobs, got %v", err)
	}
	worker, err := rt.Create(ctx, &f.project, functions.Input{Slug: new("worker"), Source: new(cronJob)})
	if err != nil {
		t.Fatal(err)
	}
	big := json.RawMessage(`"` + strings.Repeat("x", functions.MaxJobPayload) + `"`)
	if _, err := rt.Enqueue(ctx, &f.project, worker, functions.QueueInput{Payload: big}); err == nil || !strings.Contains(err.Error(), "64 KiB") {
		t.Fatalf("want the payload limit, got %v", err)
	}
	if _, err := rt.Enqueue(ctx, &f.project, worker, functions.QueueInput{Payload: json.RawMessage(`{`)}); err == nil {
		t.Fatal("the payload must be JSON")
	}
	job, err := rt.Enqueue(ctx, &f.project, worker, functions.QueueInput{Payload: json.RawMessage(`[1,2]`), DelaySeconds: 60})
	if err != nil {
		t.Fatal(err)
	}
	runJobs(t, client)
	if len(auditActions(t, client, pdb)) != 0 {
		t.Fatal("a delayed job waits")
	}
	client.Travel(61 * time.Second)
	runJobs(t, client)
	if got := auditActions(t, client, pdb); len(got) != 1 || got[0] != "cron  [1,2]" {
		t.Fatalf("the delayed job should run, got %v", got)
	}
	if _, err := functions.FindJob(ctx, &f.project, job.ID); err == nil {
		t.Fatal("the job is done")
	}

	_, err = rt.Create(ctx, &f.project, functions.Input{Slug: new("lost"), HTTP: new(false), Hooks: &[]models.FunctionHook{{Table: "posts", Event: "before_insert"}}, Source: new(`package main

import "tidepool"

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	return ctx.Queue("nowhere", nil)
}
`)})
	if err != nil {
		t.Fatal(err)
	}
	_, err = pdb.Insert(ctx, "posts", []map[string]any{{"title": "x"}}, tursodb.Actor{Role: "service", Source: "rest"})
	if err == nil || !strings.Contains(err.Error(), `function "nowhere" does not exist`) {
		t.Fatalf("queueing to a missing function fails the hook, got %v", err)
	}
}

func TestFailingJobsRetryWithBackoffThenFail(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ctx := client.Context()
	rt := services.From(ctx).Functions
	client.Freeze()

	fn, err := rt.Create(ctx, &f.project, functions.Input{Slug: new("flaky"), Source: new(failingJob)})
	if err != nil {
		t.Fatal(err)
	}
	if fn.HTTP || fn.BuildError != nil {
		t.Fatalf("a Job-only function doesn't serve HTTP, got %+v", fn)
	}
	queued, err := rt.Enqueue(ctx, &f.project, fn, functions.QueueInput{Payload: json.RawMessage(`{"to":"ada"}`)})
	if err != nil {
		t.Fatal(err)
	}
	id := "job #" + itoa(queued.ID)

	runJobs(t, client)
	job, err := functions.FindJob(ctx, &f.project, queued.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.Status != models.JobPending || job.Attempts != 1 || job.LastError == nil || *job.LastError != "mailer is down" {
		t.Fatalf("a failed attempt is retried, got %+v", job)
	}
	client.AssertDatabaseHas("function_logs", db.Values{"trigger": "job", "level": "error", "message": id + " attempt 1/3, retrying in 10s: mailer is down"})

	runJobs(t, client)
	if job, _ = functions.FindJob(ctx, &f.project, queued.ID); job.Attempts != 1 {
		t.Fatal("the retry waits for its backoff")
	}
	client.Travel(10 * time.Second)
	runJobs(t, client)
	client.AssertDatabaseHas("function_logs", db.Values{"trigger": "job", "level": "error", "message": id + " attempt 2/3, retrying in 40s: mailer is down"})
	client.Travel(40 * time.Second)
	runJobs(t, client)
	client.AssertDatabaseHas("function_logs", db.Values{"trigger": "job", "level": "error", "message": id + " failed permanently after 3 attempts: mailer is down"})

	failed, err := functions.Jobs(ctx, &f.project, functions.JobFilter{Status: models.JobFailed})
	if err != nil || len(failed) != 1 || failed[0].Attempts != 3 {
		t.Fatalf("the job should have failed, got %+v %v", failed, err)
	}
	client.Travel(time.Hour)
	runJobs(t, client)
	if job, _ = functions.FindJob(ctx, &f.project, queued.ID); job.Status != models.JobFailed || job.Attempts != 3 {
		t.Fatal("failed jobs are kept and not run again")
	}

	if _, err := functions.Jobs(ctx, &f.project, functions.JobFilter{Status: "done"}); err == nil {
		t.Fatal("unknown statuses are invalid")
	}
	job, err = functions.RetryJob(ctx, job)
	if err != nil || job.Status != models.JobPending || job.Attempts != 0 {
		t.Fatalf("retry queues the job again, got %+v %v", job, err)
	}
	if _, err := functions.RetryJob(ctx, job); err == nil {
		t.Fatal("only failed jobs can be retried")
	}

	// A disabled function fails its jobs' attempts.
	if _, err := rt.Update(ctx, &f.project, fn, functions.Input{Enabled: new(false), Source: new(cronJob)}); err != nil {
		t.Fatal(err)
	}
	runJobs(t, client)
	if job, _ = functions.FindJob(ctx, &f.project, queued.ID); job.Attempts != 1 || !strings.Contains(*job.LastError, "flaky is disabled") {
		t.Fatalf("want a failed attempt for the disabled function, got %+v", job)
	}
	if err := functions.DeleteJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if len(jobsOf(t, client, f)) != 0 {
		t.Fatal("the job is deleted")
	}
}

func TestStaleRunningJobsAreRunAgain(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ctx := client.Context()
	pdb := blogTables(t, client, f)
	rt := services.From(ctx).Functions
	client.Freeze()

	fn, err := rt.Create(ctx, &f.project, functions.Input{Slug: new("worker"), Source: new(cronJob)})
	if err != nil {
		t.Fatal(err)
	}
	job, err := rt.Enqueue(ctx, &f.project, fn, functions.QueueInput{})
	if err != nil {
		t.Fatal(err)
	}
	// As if a worker claimed it and the server died.
	if _, err := model.Query[models.FunctionJob]().WhereEq("id", job.ID).Update(ctx, db.Values{"status": models.JobRunning, "started_at": job.RunAt, "attempts": 1}); err != nil {
		t.Fatal(err)
	}
	runJobs(t, client)
	if len(auditActions(t, client, pdb)) != 0 {
		t.Fatal("a running job is left alone while it may still run")
	}
	client.Travel(functions.JobTimeout + time.Minute + time.Second)
	runJobs(t, client)
	if got := auditActions(t, client, pdb); len(got) != 1 {
		t.Fatalf("the stale job should run again, got %v", got)
	}
}

func TestSchedulesQueueOneJobPerFiring(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ctx := client.Context()
	pdb := blogTables(t, client, f)
	rt := services.From(ctx).Functions
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref + "/functions"
	client.TravelTo(time.Date(2026, 12, 21, 10, 0, 20, 0, time.UTC)).Freeze()

	api.PostJSON(base, map[string]any{"slug": "tick", "schedules": []string{" */5  * * * *", "*/5 * * * *", "0 12 * * *"}, "source": cronJob}).
		AssertCreated().AssertJSONPath("build_error", nil).AssertJSONPath("schedules", []any{"*/5 * * * *", "0 12 * * *"})
	api.PostJSON(base, map[string]any{"slug": "off", "enabled": false, "schedules": []string{"* * * * *"}, "source": cronJob}).AssertCreated()

	if err := rt.RunSchedules(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rt.RunSchedules(ctx); err != nil {
		t.Fatal(err)
	}
	// Another server firing the same minute doesn't queue it twice.
	if err := functions.NewRuntime(services.From(ctx).Turso, nil).RunSchedules(ctx); err != nil {
		t.Fatal(err)
	}
	jobs := jobsOf(t, client, f)
	if len(jobs) != 1 || jobs[0].Schedule != "*/5 * * * *" || jobs[0].Function != "tick" || string(jobs[0].Payload.V) != "null" {
		t.Fatalf("want one job for the 10:00 firing, got %+v", jobs)
	}

	runJobs(t, client)
	if got := auditActions(t, client, pdb); len(got) != 1 || got[0] != "cron */5 * * * * null" {
		t.Fatalf("the firing should run Job, got %v", got)
	}
	client.AssertDatabaseHas("function_logs", db.Values{"trigger": "cron", "level": "info"})

	// Nor does a restarted server, once the firing has run.
	if err := functions.NewRuntime(services.From(ctx).Turso, nil).RunSchedules(ctx); err != nil {
		t.Fatal(err)
	}
	runJobs(t, client)
	if got := auditActions(t, client, pdb); len(got) != 1 {
		t.Fatalf("the firing ran already, got %v", got)
	}

	client.Travel(4 * time.Minute)
	if err := rt.RunSchedules(ctx); err != nil {
		t.Fatal(err)
	}
	if len(jobsOf(t, client, f)) != 0 {
		t.Fatal("nothing fires between 10:01 and 10:04")
	}
	client.Travel(time.Minute)
	if err := rt.RunSchedules(ctx); err != nil {
		t.Fatal(err)
	}
	if len(jobsOf(t, client, f)) != 1 {
		t.Fatal("10:05 fires")
	}

	// After an outage only the last few minutes are caught up: 11:00, not
	// every firing since 10:05.
	client.TravelTo(time.Date(2026, 12, 21, 11, 2, 0, 0, time.UTC))
	if err := rt.RunSchedules(ctx); err != nil {
		t.Fatal(err)
	}
	if jobs := jobsOf(t, client, f); len(jobs) != 2 || !jobs[0].RunAt.Equal(time.Date(2026, 12, 21, 11, 0, 0, 0, time.UTC)) {
		t.Fatalf("want the 11:00 firing caught up, got %+v", jobs)
	}

	views, err := functions.Schedules(ctx, &f.project)
	if err != nil || len(views) != 3 {
		t.Fatalf("want three schedules, got %+v %v", views, err)
	}
	if views[0].Function != "off" || views[0].NextRun != nil || views[1].NextRun == nil || !views[1].NextRun.Equal(time.Date(2026, 12, 21, 11, 5, 0, 0, time.UTC)) {
		t.Fatalf("unexpected schedules %+v", views)
	}
}

func TestSchedulesAreValidated(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref + "/functions"

	api.PostJSON(base, map[string]any{"slug": "nojob", "http": true, "schedules": []string{"@daily"}}).AssertCreated().
		AssertJSONPathWhere("build_error", func(msg string) bool { return strings.Contains(msg, "func Job") })
	api.PostJSON(base, map[string]any{"slug": "bad", "schedules": []string{"61 * * * *"}, "source": cronJob}).AssertBadRequest()
	eleven := make([]string, 11)
	for i := range eleven {
		eleven[i] = itoa(int64(i)) + " * * * *"
	}
	api.PostJSON(base, map[string]any{"slug": "many", "schedules": eleven, "source": cronJob}).AssertBadRequest()
	api.PostJSON(base, map[string]any{"slug": "scheduled", "http": false, "schedules": []string{"@hourly"}}).AssertCreated().
		AssertJSONPath("build_error", nil)
	api.PatchJSON(base+"/scheduled", map[string]any{"schedules": []string{}}).AssertOK().AssertJSONPath("schedules", []any{})
}

func TestJobRunsCanBeTestedWithAPayload(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	pdb := blogTables(t, client, f)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref + "/functions"

	api.PostJSON(base, map[string]any{"slug": "mailer", "hooks": []map[string]string{{"table": "comments", "event": "after_insert"}}, "source": mailerSource}).AssertCreated()
	api.PostJSON(base+"/mailer/invoke", map[string]any{"job": map[string]any{"body": "test"}}).AssertOK().
		AssertJSONPath("ok", true).AssertJSONPath("logs.0", "mailing test attempt 1 of 1")
	api.PostJSON(base+"/mailer/invoke", map[string]any{"job": "not an object"}).AssertOK().
		AssertJSONPath("ok", false).AssertJSONPathWhere("error", func(msg string) bool { return strings.Contains(msg, "invalid job payload") })

	api.PostJSON(base, map[string]any{"slug": "tick", "schedules": []string{"@daily"}, "source": cronJob}).AssertCreated()
	api.PostJSON(base+"/tick/invoke", map[string]any{"schedule": "@daily"}).AssertOK().AssertJSONPath("ok", true)
	api.PostJSON(base+"/tick/invoke", map[string]any{"schedule": "nope"}).AssertBadRequest()

	if got := auditActions(t, client, pdb); len(got) != 2 || got[0] != "mailed test" || got[1] != "cron @daily null" {
		t.Fatalf("test runs run Job once, got %v", got)
	}
	if jobs := jobsOf(t, client, f); len(jobs) != 0 {
		t.Fatalf("test runs queue nothing, got %+v", jobs)
	}
	client.AssertDatabaseHas("function_logs", db.Values{"trigger": "test", "level": "info"})
}

func TestAStaleJobOnItsLastAttemptFails(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ctx := client.Context()
	pdb := blogTables(t, client, f)
	rt := services.From(ctx).Functions
	client.Freeze()

	fn, err := rt.Create(ctx, &f.project, functions.Input{Slug: new("worker"), Source: new(cronJob)})
	if err != nil {
		t.Fatal(err)
	}
	job, err := rt.Enqueue(ctx, &f.project, fn, functions.QueueInput{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := model.Query[models.FunctionJob]().WhereEq("id", job.ID).Update(ctx, db.Values{"status": models.JobRunning, "started_at": job.RunAt, "attempts": 3}); err != nil {
		t.Fatal(err)
	}
	client.Travel(functions.JobTimeout + time.Minute + time.Second)
	runJobs(t, client)
	if got := auditActions(t, client, pdb); len(got) != 0 {
		t.Fatalf("a job that may crash the server is not run again, got %v", got)
	}
	if jobs := jobsOf(t, client, f); len(jobs) != 1 || jobs[0].Status != models.JobFailed {
		t.Fatalf("want the job failed, got %+v", jobs)
	}
}

func TestOneProjectHoldsAtMostHalfTheWorkers(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ctx := client.Context()
	pdb := blogTables(t, client, f)
	rt := services.From(ctx).Functions
	client.Freeze()

	fn, err := rt.Create(ctx, &f.project, functions.Input{Slug: new("worker"), Source: new(cronJob)})
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if _, err := rt.Enqueue(ctx, &f.project, fn, functions.QueueInput{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := rt.RunJobs(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rt.WaitJobs(ctx); err != nil {
		t.Fatal(err)
	}
	if got := auditActions(t, client, pdb); len(got) != 4 {
		t.Fatalf("want 4 of the 5 jobs started at once, got %v", got)
	}
	runJobs(t, client)
	if got := auditActions(t, client, pdb); len(got) != 5 {
		t.Fatalf("the last job runs next, got %v", got)
	}
}

func TestJobDelaysAreCappedAtAYear(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ctx := client.Context()
	rt := services.From(ctx).Functions

	fn, err := rt.Create(ctx, &f.project, functions.Input{Slug: new("worker"), Source: new(cronJob)})
	if err != nil {
		t.Fatal(err)
	}
	// 1e10 seconds overflows time.Duration, which would make the job due now.
	if _, err := rt.Enqueue(ctx, &f.project, fn, functions.QueueInput{DelaySeconds: 10_000_000_000}); err == nil || !strings.Contains(err.Error(), "a year") {
		t.Fatalf("want the delay refused, got %v", err)
	}
	if jobs := jobsOf(t, client, f); len(jobs) != 0 {
		t.Fatalf("nothing is queued, got %+v", jobs)
	}
}

func TestOneProjectsBacklogDoesNotHoldBackOthers(t *testing.T) {
	client := platform(t)
	busy, quiet := newProject(t, client), newProject(t, client)
	ctx := client.Context()
	busyDB, quietDB := blogTables(t, client, busy), blogTables(t, client, quiet)
	rt := services.From(ctx).Functions
	client.Freeze()

	busyFn, err := rt.Create(ctx, &busy.project, functions.Input{Slug: new("worker"), Source: new(cronJob)})
	if err != nil {
		t.Fatal(err)
	}
	quietFn, err := rt.Create(ctx, &quiet.project, functions.Input{Slug: new("worker"), Source: new(cronJob)})
	if err != nil {
		t.Fatal(err)
	}
	for range 10 {
		if _, err := rt.Enqueue(ctx, &busy.project, busyFn, functions.QueueInput{}); err != nil {
			t.Fatal(err)
		}
	}
	client.Travel(time.Second)
	if _, err := rt.Enqueue(ctx, &quiet.project, quietFn, functions.QueueInput{}); err != nil {
		t.Fatal(err)
	}

	runJobs(t, client)
	if got := auditActions(t, client, busyDB); len(got) != 4 {
		t.Fatalf("want the busy project at its share of 4 workers, got %v", got)
	}
	if got := auditActions(t, client, quietDB); len(got) != 1 {
		t.Fatalf("the other project's job should run on a free worker, got %v", got)
	}
}

const slowFirstAttempt = `package main

import (
	"errors"
	"time"

	"tidepool"
)

func Job(ctx *tidepool.Context, job *tidepool.Job) error {
	if job.Attempt == 1 {
		time.Sleep(300 * time.Millisecond)
		return errors.New("slow failure")
	}
	time.Sleep(time.Second)
	return nil
}
`

func TestAStaleAttemptDoesNotOverwriteTheNextOne(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ctx := client.Context()
	rt := services.From(ctx).Functions
	client.Freeze()

	fn, err := rt.Create(ctx, &f.project, functions.Input{Slug: new("worker"), Source: new(slowFirstAttempt)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Enqueue(ctx, &f.project, fn, functions.QueueInput{}); err != nil {
		t.Fatal(err)
	}
	if err := rt.RunJobs(ctx); err != nil {
		t.Fatal(err)
	}
	// The first attempt looks stale, so the second starts while it still runs.
	client.Travel(functions.JobTimeout + time.Minute + time.Second)
	if err := rt.RunJobs(ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(700 * time.Millisecond)
	if jobs := jobsOf(t, client, f); len(jobs) != 1 || jobs[0].Status != models.JobRunning || jobs[0].Attempts != 2 {
		t.Fatalf("the first attempt's failure must leave the second running, got %+v", jobs)
	}
	if err := rt.WaitJobs(ctx); err != nil {
		t.Fatal(err)
	}
	if jobs := jobsOf(t, client, f); len(jobs) != 0 {
		t.Fatalf("the second attempt succeeded, got %+v", jobs)
	}
}

func TestShutdownWaitsForRunningJobs(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ctx := client.Context()
	pdb := blogTables(t, client, f)
	rt := services.From(ctx).Functions

	fn, err := rt.Create(ctx, &f.project, functions.Input{Slug: new("worker"), Source: new(`package main

import (
	"time"

	"tidepool"
)

func Job(ctx *tidepool.Context, job *tidepool.Job) error {
	time.Sleep(200 * time.Millisecond)
	_, err := ctx.DB.Insert("audit", map[string]any{"action": "done"})
	return err
}
`)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Enqueue(ctx, &f.project, fn, functions.QueueInput{}); err != nil {
		t.Fatal(err)
	}
	if err := rt.RunJobs(ctx); err != nil {
		t.Fatal(err)
	}
	if err := client.Tick("functions:drain-jobs"); err != nil {
		t.Fatal(err)
	}
	if got := auditActions(t, client, pdb); len(got) != 1 {
		t.Fatalf("the running job should finish before the server stops, got %v", got)
	}
	if jobs := jobsOf(t, client, f); len(jobs) != 0 {
		t.Fatalf("the finished job is removed, got %+v", jobs)
	}
}

func TestAFailedScheduleRunIsRetried(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ctx := client.Context()
	rt := services.From(ctx).Functions
	client.TravelTo(time.Date(2026, 12, 21, 10, 0, 20, 0, time.UTC)).Freeze()

	if _, err := rt.Create(ctx, &f.project, functions.Input{Slug: new("tick"), Schedules: &[]string{"* * * * *"}, Source: new(cronJob)}); err != nil {
		t.Fatal(err)
	}
	failing, cancel := context.WithCancel(ctx)
	cancel()
	if err := rt.RunSchedules(failing); err == nil {
		t.Fatal("want the run to fail")
	}
	client.Travel(time.Minute)
	if err := rt.RunSchedules(ctx); err != nil {
		t.Fatal(err)
	}
	if jobs := jobsOf(t, client, f); len(jobs) != 2 {
		t.Fatalf("want the 10:00 firing queued late plus 10:01, got %+v", jobs)
	}
}

func TestCronFiringsRespectThePendingJobLimit(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ctx := client.Context()
	rt := services.From(ctx).Functions
	client.TravelTo(time.Date(2026, 12, 21, 10, 0, 20, 0, time.UTC)).Freeze()

	fn, err := rt.Create(ctx, &f.project, functions.Input{Slug: new("tick"), Schedules: &[]string{"* * * * *"}, Source: new(cronJob)})
	if err != nil {
		t.Fatal(err)
	}
	rows := make([]db.Values, 0, 500)
	for i := range functions.MaxPendingJobs {
		rows = append(rows, db.Values{
			"project_id": f.project.ID, "function_id": fn.ID, "payload": "null", "status": models.JobPending,
			"attempts": 0, "max_attempts": 3, "run_at": client.Now().Add(time.Hour), "created_at": client.Now(), "updated_at": client.Now(),
		})
		if len(rows) == cap(rows) || i == functions.MaxPendingJobs-1 {
			if err := db.Table("function_jobs").Insert(ctx, rows...); err != nil {
				t.Fatal(err)
			}
			rows = rows[:0]
		}
	}

	if err := rt.RunSchedules(ctx); err != nil {
		t.Fatal(err)
	}
	n, err := model.Query[models.FunctionJob]().WhereEq("project_id", f.project.ID).WhereNotNull("unique_key").Count(ctx)
	if err != nil || n != 0 {
		t.Fatalf("a project at its pending limit queues no firings, got %d %v", n, err)
	}
}

func TestFiringsMissedDuringARestartAreCaughtUp(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ctx := client.Context()
	blogTables(t, client, f)
	client.TravelTo(time.Date(2026, 12, 21, 10, 3, 0, 0, time.UTC)).Freeze()
	client.WithToken(f.service).PostJSON("/api/v1/projects/"+f.project.Ref+"/functions",
		map[string]any{"slug": "tick", "schedules": []string{"0,5 * * * *"}, "source": cronJob}).AssertCreated()

	// The server was down at 10:05; 10:00 was before the function existed.
	client.TravelTo(time.Date(2026, 12, 21, 10, 6, 30, 0, time.UTC)).Freeze()
	if err := functions.NewRuntime(services.From(ctx).Turso, nil).RunSchedules(ctx); err != nil {
		t.Fatal(err)
	}
	if jobs := jobsOf(t, client, f); len(jobs) != 1 {
		t.Fatalf("want the 10:05 firing only, got %+v", jobs)
	}
}
