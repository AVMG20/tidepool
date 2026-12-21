package feature_test

import (
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

const mailerJob = `package main

import (
	"errors"

	"tidepool"
)

func Job(ctx *tidepool.Context, job *tidepool.Job) error {
	if job.Schedule != "" {
		ctx.Log("tick", job.Schedule)
		return nil
	}
	var input struct {
		To string ` + "`json:\"to\"`" + `
	}
	if err := job.JSON(&input); err != nil {
		return err
	}
	if input.To == "" {
		return errors.New("no recipient")
	}
	ctx.Log("mailing", input.To)
	return nil
}
`

func TestJobsCanBeQueuedListedRetriedAndDeleted(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	base := "/api/v1/projects/" + f.project.Ref
	api := client.WithToken(f.service)

	api.PostJSON(base+"/functions", map[string]any{"slug": "mailer", "http": false, "source": mailerJob, "schedules": []string{"*/5 * * * *", "@daily"}}).AssertCreated().
		AssertJSONPath("build_error", nil).AssertJSONCount("schedules", 2)
	api.PostJSON(base+"/functions", map[string]any{"slug": "bad-cron", "http": false, "source": mailerJob, "schedules": []string{"61 * * * *"}}).AssertStatus(400)

	client.GetJSON(base + "/jobs").AssertUnauthorized()
	client.WithToken(f.anon).GetJSON(base + "/jobs").AssertForbidden()
	client.WithToken(f.anon).PostJSON(base+"/functions/mailer/jobs", map[string]any{"payload": map[string]any{"to": "ada@example.com"}}).AssertForbidden()

	queued := api.PostJSON(base+"/functions/mailer/jobs", map[string]any{"payload": map[string]any{"to": "ada@example.com"}}).AssertCreated().
		AssertJSONPath("status", models.JobPending).AssertJSONPath("payload.to", "ada@example.com")
	id := int64(queued.JSON[map[string]any]()["id"].(float64))
	api.PostJSON(base+"/functions/mailer/jobs", map[string]any{"payload": map[string]any{}, "delay_seconds": 3600}).AssertCreated()
	api.PostJSON(base+"/functions/missing/jobs", map[string]any{"payload": 1}).AssertNotFound()

	api.GetJSON(base+"/jobs").AssertOK().AssertJSONCount("", 2).AssertJSONPath("0.function", "mailer")
	api.GetJSON(base+"/jobs?function=mailer&status=pending&limit=1").AssertOK().AssertJSONCount("", 1)
	api.GetJSON(base+"/jobs?status=failed").AssertOK().AssertJSONCount("", 0)

	api.PostJSON(base+"/jobs/"+itoa(id)+"/retry", nil).AssertStatus(400)
	if _, err := model.Query[models.FunctionJob]().WhereEq("id", id).Update(client.Context(), db.Values{"status": models.JobFailed, "attempts": 3, "last_error": "boom"}); err != nil {
		t.Fatal(err)
	}
	api.GetJSON(base+"/jobs?status=failed").AssertOK().AssertJSONCount("", 1).AssertJSONPath("0.last_error", "boom")
	api.PostJSON(base+"/jobs/"+itoa(id)+"/retry", nil).AssertOK().AssertJSONPath("status", models.JobPending).AssertJSONPath("attempts", 0)

	other := newProject(t, client)
	client.WithToken(other.service).DeleteJSON("/api/v1/projects/" + other.project.Ref + "/jobs/" + itoa(id)).AssertNotFound()
	api.DeleteJSON(base + "/jobs/" + itoa(id)).AssertNoContent()
	api.DeleteJSON(base + "/jobs/" + itoa(id)).AssertNotFound()
	api.DeleteJSON(base + "/jobs/nope").AssertNotFound()
	client.AssertDatabaseMissing("function_jobs", db.Values{"id": id})
}

func TestSchedulesListTheirNextRun(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	base := "/api/v1/projects/" + f.project.Ref
	api := client.WithToken(f.service)

	api.PostJSON(base+"/functions", map[string]any{"slug": "mailer", "http": false, "source": mailerJob, "schedules": []string{"0 9 * * mon-fri"}}).AssertCreated()
	api.PostJSON(base+"/functions", map[string]any{"slug": "paused", "http": false, "enabled": false, "source": mailerJob, "schedules": []string{"@hourly"}}).AssertCreated()

	schedules := api.GetJSON(base+"/schedules").AssertOK().AssertJSONCount("", 2).JSON[[]map[string]any]()
	for _, s := range schedules {
		switch s["function"] {
		case "mailer":
			if s["schedule"] != "0 9 * * mon-fri" || s["enabled"] != true || !strings.Contains(s["next_run"].(string), "T09:00:00") {
				t.Errorf("unexpected schedule %v", s)
			}
		case "paused":
			if s["enabled"] != false || s["next_run"] != nil {
				t.Errorf("a disabled function's schedule never runs, got %v", s)
			}
		}
	}

	api.PatchJSON(base+"/functions/mailer", map[string]any{"schedules": []string{}}).AssertOK().AssertJSONCount("schedules", 0)
	api.GetJSON(base+"/schedules").AssertOK().AssertJSONCount("", 1)
}

func TestJobsCanBeTestedWithAPayload(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	base := "/api/v1/projects/" + f.project.Ref + "/functions"
	api := client.WithToken(f.service)
	api.PostJSON(base, map[string]any{"slug": "mailer", "http": false, "source": mailerJob}).AssertCreated()

	api.PostJSON(base+"/mailer/invoke", map[string]any{"job": map[string]any{"to": "ada@example.com"}}).AssertOK().
		AssertJSONPath("ok", true).AssertJSONPath("logs.0", "mailing ada@example.com")
	api.PostJSON(base+"/mailer/invoke", map[string]any{"job": map[string]any{}}).AssertOK().
		AssertJSONPath("ok", false).AssertJSONPath("error", "no recipient")
	api.PostJSON(base+"/mailer/invoke", map[string]any{"schedule": "*/5 * * * *"}).AssertOK().
		AssertJSONPath("ok", true).AssertJSONPath("logs.0", "tick */5 * * * *")
	client.AssertDatabaseCount("function_jobs", 0)
}

func TestFunctionPagesShowJobsAndSchedules(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref
	api.PostJSON(base+"/functions", map[string]any{"slug": "mailer", "http": false, "source": mailerJob, "schedules": []string{"@daily"}}).AssertCreated()
	api.PostJSON(base+"/functions/mailer/jobs", map[string]any{"payload": map[string]any{"to": "ada@example.com"}}).AssertCreated()
	page := client.ActingAs(&f.user)

	page.Get("/project/"+f.project.Ref+"/functions").AssertOK().AssertInertia("Project/Functions/Index").
		AssertPropCount("schedules", 1).AssertPropCount("jobs", 1).AssertProp("jobs.0.function", "mailer")
	page.Get("/project/"+f.project.Ref+"/functions/mailer").AssertOK().AssertInertia("Project/Functions/Edit").
		AssertPropCount("jobs", 1).AssertPropCount("function.schedules", 1)
}
