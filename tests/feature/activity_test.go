package feature_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/access"
	"app/activity"
	"app/models"
)

// callThrough sends a request for path through activity.RecordFailures to a
// handler answering res.
func callThrough(t *testing.T, client *laraveltest.Client, ref, method, path, key string, res *web.Response) {
	t.Helper()
	req := httptest.NewRequest(method, path+"?select=secret", nil)
	req.SetPathValue("ref", ref)
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	activity.RecordFailures{}.Handle(web.NewRequest(req).WithContext(client.Context()), func(*web.Request) *web.Response { return res })
}

func TestFailedClientRequestsAreRecorded(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ref := f.project.Ref

	callThrough(t, client, ref, "GET", "/rest/v1/"+ref+"/orders", f.anon, web.JSON(map[string]any{"ok": true}))
	client.AssertDatabaseCount("request_logs", 0)

	callThrough(t, client, ref, "POST", "/rest/v1/"+ref+"/orders", "tp_wrong", access.Deny(http.StatusUnauthorized, "invalid API key or JWT for this project"))
	callThrough(t, client, ref, "POST", "/storage/v1/"+ref+"/object/a/b", "", access.Deny(http.StatusForbidden, strings.Repeat("x", 600)))
	callThrough(t, client, ref, "GET", "/functions/v1/"+ref+"/boom", f.anon, web.JSON(map[string]any{"error": "boom"}).WithStatus(500))
	callThrough(t, client, ref, "GET", "/auth/v1/"+ref+"/user", f.service, web.Text("nope").WithStatus(404))
	callThrough(t, client, "missing", "GET", "/rest/v1/missing/orders", "", access.Deny(http.StatusNotFound, "project not found"))

	client.AssertDatabaseCount("request_logs", 4)
	client.AssertDatabaseHas("request_logs", db.Values{"project_id": f.project.ID, "method": "POST", "path": "/rest/v1/" + ref + "/orders",
		"status": 401, "message": "invalid API key or JWT for this project", "surface": "rest", "role": "invalid"})
	client.AssertDatabaseHas("request_logs", db.Values{"surface": "functions", "message": "boom", "status": 500, "role": "anon"})
	client.AssertDatabaseHas("request_logs", db.Values{"surface": "auth", "message": "nope", "role": "service"})
	long, err := model.Query[models.RequestLog]().WhereEq("surface", "storage").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if long.Role != "none" || len(long.Message) > 510 || !strings.HasSuffix(long.Message, "…") {
		t.Fatalf("want a truncated message from a keyless caller, got %q (%s)", long.Message, long.Role)
	}
	if rows, _ := model.Query[models.RequestLog]().Where("path", "like", "%select%").Count(client.Context()); rows != 0 {
		t.Fatal("the query string (which may hold a key) must not be recorded")
	}
}

func TestTruncatedPathsKeepWhatFollowsInvalidUTF8(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ref := f.project.Ref

	callThrough(t, client, ref, "GET", "/rest/v1/"+ref+"/t%FF"+strings.Repeat("a", 600), "", access.Deny(http.StatusUnauthorized, "no key"))
	row, err := model.Query[models.RequestLog]().WhereEq("project_id", f.project.ID).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if want := "/rest/v1/" + ref + "/t\uFFFDaaa"; !strings.HasPrefix(row.Path, want) || len(row.Path) < 490 || !strings.HasSuffix(row.Path, "a…") {
		t.Fatalf("want the path cut at 500 bytes with the invalid byte replaced, got %q", row.Path)
	}
}

func TestRequestLogsKeepTheNewestThousandPerProject(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	other := newProject(t, client)

	old := make([]models.RequestLog, 1000)
	for i := range old {
		old[i] = models.RequestLog{ProjectID: f.project.ID, Method: "GET", Path: "/old", Status: 400}
	}
	if err := model.CreateMany(client.Context(), old); err != nil {
		t.Fatal(err)
	}
	callThrough(t, client, other.project.Ref, "GET", "/rest/v1/x", "", access.Deny(400, "other"))
	callThrough(t, client, f.project.Ref, "GET", "/rest/v1/new", "", access.Deny(400, "new"))

	client.AssertDatabaseCount("request_logs", 1001)
	client.AssertDatabaseHas("request_logs", db.Values{"project_id": f.project.ID, "path": "/rest/v1/new"})
	client.AssertDatabaseHas("request_logs", db.Values{"project_id": other.project.ID})
	if first, _ := model.Query[models.RequestLog]().WhereEq("project_id", f.project.ID).OrderBy("id").First(client.Context()); first.ID == old[0].ID {
		t.Fatal("the oldest request should have been dropped")
	}
}

func TestActivityMergesEverySourceNewestFirst(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	ctx := client.Context()
	api.PostJSON("/api/v1/projects/"+f.project.Ref+"/functions", map[string]any{"slug": "checkout"}).AssertCreated()
	fn, err := model.Query[models.Function]().WhereEq("slug", "checkout").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	hook := models.Webhook{ProjectID: f.project.ID, Name: "orders", URL: "https://example.com/hook", Table: "orders", Secret: "s", Enabled: true}
	hook.Events.V, hook.Headers.V = []string{"INSERT"}, map[string]string{}
	if err := model.Create(ctx, &hook); err != nil {
		t.Fatal(err)
	}

	start := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	client.TravelTo(start)
	create := func(rows ...any) {
		t.Helper()
		for _, row := range rows {
			var err error
			switch r := row.(type) {
			case *models.FunctionLog:
				err = model.Create(ctx, r)
			case *models.WebhookDelivery:
				err = model.Create(ctx, r)
			case *models.RequestLog:
				err = model.Create(ctx, r)
			case *models.FunctionJob:
				err = model.Create(ctx, r)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	status, failure := int64(200), "the endpoint answered 500"
	create(
		&models.FunctionLog{ProjectID: f.project.ID, FunctionID: fn.ID, Trigger: "http", Level: "log", Message: "a ctx.Log line"},
		&models.FunctionLog{ProjectID: f.project.ID, FunctionID: fn.ID, Trigger: "http", Level: "info", Message: "http ok", Status: 200, DurationMS: 3},
		&models.FunctionLog{ProjectID: f.project.ID, FunctionID: fn.ID, Trigger: "job", Level: "error", Message: "job #1 failed permanently after 3 attempts: down", Status: 500},
		&models.FunctionLog{ProjectID: f.project.ID, FunctionID: fn.ID, Trigger: "cron", Level: "info", Message: "job #2 ok", Status: 200},
		&models.WebhookDelivery{WebhookID: hook.ID, ProjectID: f.project.ID, Event: "INSERT", Payload: "{}", StatusCode: &status, Attempt: 1},
		&models.WebhookDelivery{WebhookID: hook.ID, ProjectID: f.project.ID, Event: "INSERT", Payload: "{}", Error: &failure, Attempt: 2},
		&models.RequestLog{ProjectID: f.project.ID, Method: "POST", Path: "/rest/v1/x/orders", Status: 422, Message: "rejected", Surface: "rest", Role: "anon"},
	)
	client.TravelTo(start.Add(time.Minute))
	create(&models.RequestLog{ProjectID: f.project.ID, Method: "GET", Path: "/rest/v1/x/late", Status: 404, Surface: "rest"})
	jobs := []models.FunctionJob{
		{ProjectID: f.project.ID, FunctionID: fn.ID, Status: models.JobPending, RunAt: start},
		{ProjectID: f.project.ID, FunctionID: fn.ID, Status: models.JobFailed, RunAt: start},
	}
	for i := range jobs {
		jobs[i].Payload.V = []byte("null")
		create(&jobs[i])
	}
	other := newProject(t, client)
	create(&models.RequestLog{ProjectID: other.project.ID, Method: "GET", Path: "/elsewhere", Status: 500})

	all, err := activity.List(ctx, &f.project, activity.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 7 || all[0].Title != "GET /rest/v1/x/late" {
		t.Fatalf("want the 7 entries of this project (no ctx.Log lines), the late one first, got %+v", all)
	}
	for _, e := range all {
		if e.Source == activity.SourceFunction && e.Trigger == "http" {
			if e.Level != "ok" || e.Function != "checkout" || e.Title != "checkout http" || e.Link != "/project/"+f.project.Ref+"/functions/checkout" {
				t.Errorf("function entry: %+v", e)
			}
		}
		if e.Source == activity.SourceWebhook && e.Level == "error" && (e.Title != "orders INSERT" || !strings.Contains(e.Detail, "500")) {
			t.Errorf("webhook entry: %+v", e)
		}
	}

	// Paging through entries that share a timestamp returns each once.
	seen := map[string]bool{}
	before := ""
	for range 10 {
		page, err := activity.List(ctx, &f.project, activity.Filter{Limit: 2, Before: before})
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		for _, e := range page {
			if seen[e.ID] {
				t.Fatalf("%s came twice", e.ID)
			}
			seen[e.ID] = true
		}
		before = page[len(page)-1].ID
	}
	if len(seen) != 7 {
		t.Fatalf("paging should reach all 7 entries, got %v", seen)
	}

	cases := []struct {
		filter activity.Filter
		want   int
	}{
		{activity.Filter{Source: "api"}, 2},
		{activity.Filter{Source: "function"}, 1},
		{activity.Filter{Source: "job"}, 2},
		{activity.Filter{Source: "job", Level: "error"}, 1},
		{activity.Filter{Source: "webhook", Level: "ok"}, 1},
		{activity.Filter{Level: "error"}, 4},
		{activity.Filter{Level: "ok"}, 3},
		{activity.Filter{Source: "api", Level: "ok"}, 0},
	}
	for _, tc := range cases {
		got, err := activity.List(ctx, &f.project, tc.filter)
		if err != nil || len(got) != tc.want {
			t.Errorf("%+v: want %d entries, got %d (%v)", tc.filter, tc.want, len(got), err)
		}
	}
	for _, bad := range []activity.Filter{{Source: "mail"}, {Level: "warn"}, {Before: "nope"}, {Before: "fn-999999"}} {
		if _, err := activity.List(ctx, &f.project, bad); err == nil {
			t.Errorf("%+v should be rejected", bad)
		}
	}

	sum, err := activity.Summary(ctx, &f.project, start)
	if err != nil {
		t.Fatal(err)
	}
	want := activity.Totals{
		API:         activity.Counts{Error: 2},
		Function:    activity.Counts{OK: 1},
		Job:         activity.Counts{OK: 1, Error: 1},
		Webhook:     activity.Counts{OK: 1, Error: 1},
		PendingJobs: 1,
		FailedJobs:  1,
	}
	if sum != want {
		t.Fatalf("summary: want %+v, got %+v", want, sum)
	}
	if recent, _ := activity.Summary(ctx, &f.project, start.Add(30*time.Second)); recent.API.Error != 1 || recent.Function.OK != 0 {
		t.Fatalf("since limits the counts, got %+v", recent)
	}
}
