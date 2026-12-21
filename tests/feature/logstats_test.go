package feature_test

import (
	"testing"
	"time"

	"go.laravel.com/model"

	"app/activity"
	"app/models"
)

func TestLogStatsCountActivityPerBucketBySourceAndLevel(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	other := newProject(t, client)
	ctx := client.Context()
	base := "/api/v1/projects/" + f.project.Ref
	api := client.WithToken(f.service)

	api.PostJSON(base+"/functions", map[string]any{"slug": "checkout"}).AssertCreated()
	fn, err := model.Query[models.Function]().WhereEq("slug", "checkout").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	hook := models.Webhook{ProjectID: f.project.ID, Name: "orders", URL: "https://example.com/hook", Table: "orders", Secret: "s", Enabled: true}
	hook.Events.V, hook.Headers.V = []string{"INSERT"}, map[string]string{}
	if err := model.Create(ctx, &hook); err != nil {
		t.Fatal(err)
	}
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
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	}

	start := time.Date(2026, 12, 21, 9, 0, 10, 0, time.UTC)
	client.TravelTo(start)
	failure := "the endpoint answered 500"
	create(
		&models.FunctionLog{ProjectID: f.project.ID, FunctionID: fn.ID, Trigger: "http", Level: "log", Message: "a ctx.Log line"},
		&models.FunctionLog{ProjectID: f.project.ID, FunctionID: fn.ID, Trigger: "http", Level: "info", Status: 200},
		&models.FunctionLog{ProjectID: f.project.ID, FunctionID: fn.ID, Trigger: "job", Level: "error", Status: 500},
		&models.FunctionLog{ProjectID: f.project.ID, FunctionID: fn.ID, Trigger: "cron", Level: "info", Status: 200},
		&models.WebhookDelivery{WebhookID: hook.ID, ProjectID: f.project.ID, Event: "INSERT", Payload: "{}", Attempt: 1},
		&models.WebhookDelivery{WebhookID: hook.ID, ProjectID: f.project.ID, Event: "INSERT", Payload: "{}", Error: &failure, Attempt: 2},
		&models.RequestLog{ProjectID: f.project.ID, Method: "GET", Path: "/rest/v1/x/orders", Status: 404, Surface: "rest"},
		&models.RequestLog{ProjectID: other.project.ID, Method: "GET", Path: "/elsewhere", Status: 500},
	)
	client.TravelTo(start.Add(31 * time.Minute))
	create(&models.RequestLog{ProjectID: f.project.ID, Method: "GET", Path: "/rest/v1/x/late", Status: 401, Surface: "rest"})
	client.TravelTo(start.Add(time.Hour))

	type counts struct {
		OK    int `json:"ok"`
		Error int `json:"error"`
	}
	type bucket struct {
		At       time.Time `json:"at"`
		API      counts    `json:"api"`
		Function counts    `json:"function"`
		Job      counts    `json:"job"`
		Webhook  counts    `json:"webhook"`
	}
	type stats struct {
		Range         string   `json:"range"`
		BucketSeconds int      `json:"bucket_seconds"`
		Buckets       []bucket `json:"buckets"`
	}

	hour := api.GetJSON(base + "/logs/stats?range=1h").AssertOK().JSON[stats]()
	if hour.Range != "1h" || hour.BucketSeconds != 60 || len(hour.Buckets) != 61 {
		t.Fatalf("want 61 one-minute buckets (the hour and the current minute), got %s, %ds, %d", hour.Range, hour.BucketSeconds, len(hour.Buckets))
	}
	first := hour.Buckets[0]
	if !first.At.Equal(time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("the first bucket should start on the minute, got %v", first.At)
	}
	want := bucket{At: first.At, API: counts{0, 1}, Function: counts{1, 0}, Job: counts{1, 1}, Webhook: counts{1, 1}}
	if first != want {
		t.Fatalf("first bucket: want %+v, got %+v", want, first)
	}
	if late := hour.Buckets[31]; late.API.Error != 1 || late.Function != (counts{}) {
		t.Fatalf("the late API error belongs in minute 31, got %+v", late)
	}
	total := 0
	for _, b := range hour.Buckets {
		total += b.API.OK + b.API.Error + b.Function.OK + b.Function.Error + b.Job.OK + b.Job.Error + b.Webhook.OK + b.Webhook.Error
	}
	if total != 7 {
		t.Fatalf("want this project's 7 entries (no ctx.Log lines, nothing from the other project), got %d", total)
	}

	day := api.GetJSON(base + "/logs/stats").AssertOK().JSON[stats]()
	if day.Range != "24h" || day.BucketSeconds != 1800 || len(day.Buckets) != 49 {
		t.Fatalf("want 24h in 49 half-hour buckets by default, got %s, %ds, %d", day.Range, day.BucketSeconds, len(day.Buckets))
	}
	if b := day.Buckets[46]; !b.At.Equal(time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)) || b.API.Error != 1 || b.Job != (counts{1, 1}) {
		t.Fatalf("the 9:00 half hour: %+v", b)
	}
	if b := day.Buckets[47]; b.API.Error != 1 {
		t.Fatalf("the 9:30 half hour holds the late API error: %+v", b)
	}

	jobErrors := api.GetJSON(base + "/logs/stats?range=1h&source=job&level=error").AssertOK().JSON[stats]()
	if b := jobErrors.Buckets[0]; b.Job != (counts{0, 1}) || b.API != (counts{}) || b.Webhook != (counts{}) || b.Function != (counts{}) {
		t.Fatalf("source=job&level=error: %+v", b)
	}
	ok := api.GetJSON(base + "/logs/stats?range=1h&level=ok").AssertOK().JSON[stats]()
	if b := ok.Buckets[0]; b.API != (counts{}) || b.Function != (counts{1, 0}) || b.Webhook != (counts{1, 0}) {
		t.Fatalf("level=ok: %+v", b)
	}

	client.GetJSON(base + "/logs/stats").AssertUnauthorized()
	client.WithToken(f.anon).GetJSON(base + "/logs/stats").AssertForbidden()
	client.WithToken(other.service).GetJSON(base + "/logs/stats").AssertUnauthorized()
	api.GetJSON(base + "/logs/stats?range=30d").AssertBadRequest()
	api.GetJSON(base + "/logs/stats?source=nope").AssertBadRequest()
	api.GetJSON(base + "/logs/stats?level=warn").AssertBadRequest()

	if _, err := activity.Histogram(ctx, &f.project, activity.HistogramFilter{
		Since: start.Add(-24 * time.Hour), Until: start, Bucket: time.Minute,
	}); err == nil {
		t.Fatal("more than 200 buckets should be refused")
	}
}
