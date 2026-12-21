package feature_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/services"
	"app/tursodb"
	"app/webhooks"
)

type receiver struct {
	mu       sync.Mutex
	requests []received
	status   int
}

type received struct {
	header http.Header
	body   []byte
}

func (rc *receiver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	rc.mu.Lock()
	defer rc.mu.Unlock()
	rc.requests = append(rc.requests, received{header: r.Header.Clone(), body: body})
	w.WriteHeader(rc.status)
}

func (rc *receiver) all() []received {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return append([]received(nil), rc.requests...)
}

// deliverWebhooks makes the deliveries that are due and waits for them.
func deliverWebhooks(t *testing.T, client *laraveltest.Client) {
	t.Helper()
	if err := client.Tick("webhooks:deliver"); err != nil {
		t.Fatal(err)
	}
	if err := services.From(client.Context()).Webhooks.Wait(client.Context()); err != nil {
		t.Fatal(err)
	}
}

var privateNetwork = map[string]string{"TIDEPOOL_ALLOW_PRIVATE_NETWORK": "true"}

func TestWebhooksDeliverSignedChanges(t *testing.T) {
	client := platform(t, privateNetwork)
	f := newProject(t, client)
	pdb := blogTables(t, client, f)
	rc := &receiver{status: http.StatusOK}
	srv := httptest.NewServer(rc)
	t.Cleanup(srv.Close)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref + "/webhooks"
	deliverWebhooks(t, client)

	client.WithToken(f.anon).PostJSON(base, map[string]any{"url": srv.URL}).AssertForbidden()
	api.PostJSON(base, map[string]any{"url": "ftp://example.com"}).AssertBadRequest()
	api.PostJSON(base, map[string]any{"url": srv.URL, "events": []string{"TRUNCATE"}}).AssertBadRequest()
	created := api.PostJSON(base, map[string]any{"name": "Posts", "url": srv.URL, "table": "posts", "events": []string{"INSERT"}}).AssertCreated().
		AssertJSONPath("table", "posts").JSON[map[string]any]()
	secret := created["secret"].(string)
	id := int64(created["id"].(float64))

	actor := tursodb.Actor{Role: "service", Source: "rest"}
	if _, err := pdb.Insert(client.Context(), "posts", []map[string]any{{"title": "Hello", "public": true}}, actor); err != nil {
		t.Fatal(err)
	}
	if _, err := pdb.Insert(client.Context(), "comments", []map[string]any{{"post_id": 1, "body": "ignored"}}, actor); err != nil {
		t.Fatal(err)
	}
	deliverWebhooks(t, client)

	got := rc.all()
	if len(got) != 1 {
		t.Fatalf("want 1 delivery, got %d", len(got))
	}
	if sig := got[0].header.Get("X-Tidepool-Signature"); sig != webhooks.Sign(secret, got[0].body) {
		t.Fatalf("bad signature %q", sig)
	}
	var payload webhooks.Payload
	if err := json.Unmarshal(got[0].body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Type != "INSERT" || payload.Table != "posts" || payload.Record["title"] != "Hello" || payload.Project != f.project.Ref || got[0].header.Get("X-Tidepool-Event") != "INSERT" || got[0].header.Get("X-Tidepool-Delivery") == "" {
		t.Fatalf("unexpected delivery %s %v", got[0].body, got[0].header)
	}
	client.AssertDatabaseHas("webhook_deliveries", db.Values{"webhook_id": id, "event": "INSERT", "status_code": 200, "attempt": 1})

	api.PostJSON(base+"/"+itoa(id)+"/test", nil).AssertOK().AssertJSONPath("event", "TEST").AssertJSONPath("status_code", 200)
	api.GetJSON(base+"/"+itoa(id)+"/deliveries").AssertOK().AssertJSONCount("", 2)

	rotated := api.PostJSON(base+"/"+itoa(id)+"/rotate-secret", nil).AssertOK().JSON[map[string]any]()["secret"].(string)
	if rotated == secret || !strings.HasPrefix(rotated, "whsec_") {
		t.Fatalf("want a new secret, got %q", rotated)
	}
	api.PostJSON(base+"/"+itoa(id)+"/test", nil).AssertOK()
	if last := rc.all()[len(rc.all())-1]; last.header.Get("X-Tidepool-Signature") != webhooks.Sign(rotated, last.body) {
		t.Fatal("deliveries after a rotation must be signed with the new secret")
	}
	api.PostJSON(base+"/nope/rotate-secret", nil).AssertNotFound()
	client.WithToken(f.anon).PostJSON(base+"/"+itoa(id)+"/rotate-secret", nil).AssertForbidden()
	api.PatchJSON(base+"/"+itoa(id), map[string]any{"enabled": false}).AssertOK().AssertJSONPath("enabled", false).AssertJSONMissingPath("secret")
	api.DeleteJSON(base + "/" + itoa(id)).AssertNoContent()
	api.GetJSON(base).AssertOK().AssertJSONCount("", 0)
}

func TestWebhooksRetryFailedDeliveries(t *testing.T) {
	client := platform(t, privateNetwork)
	f := newProject(t, client)
	pdb := blogTables(t, client, f)
	rc := &receiver{status: http.StatusInternalServerError}
	srv := httptest.NewServer(rc)
	t.Cleanup(srv.Close)
	services.From(client.Context()).Webhooks.Backoff = []time.Duration{0}
	deliverWebhooks(t, client)

	client.WithToken(f.service).PostJSON("/api/v1/projects/"+f.project.Ref+"/webhooks", map[string]any{"url": srv.URL}).AssertCreated()
	if _, err := pdb.Delete(client.Context(), "posts", []tursodb.Filter{{Column: "title", Op: "eq", Value: "Draft"}}, tursodb.Actor{Role: "service", Source: "rest"}); err != nil {
		t.Fatal(err)
	}
	deliverWebhooks(t, client)

	if n := len(rc.all()); n != webhooks.Attempts {
		t.Fatalf("want %d attempts, got %d", webhooks.Attempts, n)
	}
	client.AssertDatabaseHas("webhook_deliveries", db.Values{"event": "DELETE", "status_code": 500, "attempt": 3, "error": "the endpoint answered 500"})
}

func TestWebhooksCannotReachPrivateNetworksByDefault(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	rc := &receiver{status: http.StatusOK}
	srv := httptest.NewServer(rc)
	t.Cleanup(srv.Close)
	base := "/api/v1/projects/" + f.project.Ref + "/webhooks"
	api := client.WithToken(f.service)

	id := int64(api.PostJSON(base, map[string]any{"url": srv.URL}).AssertCreated().JSON[map[string]any]()["id"].(float64))
	api.PostJSON(base+"/"+itoa(id)+"/test", nil).AssertOK().
		AssertJSONPathWhere("error", func(msg string) bool { return strings.Contains(msg, "not allowed") })

	if n := len(rc.all()); n != 0 {
		t.Fatalf("the private endpoint was reached %d times", n)
	}
}

func TestWebhooksDeliverEveryRowOfALargeWrite(t *testing.T) {
	client := platform(t, privateNetwork)
	f := newProject(t, client)
	pdb := blogTables(t, client, f)
	rc := &receiver{status: http.StatusOK}
	srv := httptest.NewServer(rc)
	t.Cleanup(srv.Close)
	deliverWebhooks(t, client)

	client.WithToken(f.service).PostJSON("/api/v1/projects/"+f.project.Ref+"/webhooks", map[string]any{"url": srv.URL}).AssertCreated()
	rows := make([]map[string]any, 700)
	for i := range rows {
		rows[i] = map[string]any{"title": "Post " + itoa(int64(i))}
	}
	if _, err := pdb.Insert(client.Context(), "posts", rows, tursodb.Actor{Role: "service", Source: "rest"}); err != nil {
		t.Fatal(err)
	}
	deliverWebhooks(t, client)

	if n := len(rc.all()); n != len(rows) {
		t.Fatalf("want %d deliveries, got %d", len(rows), n)
	}
}

func TestWebhookRetriesUseTheWebhookAsItIsNow(t *testing.T) {
	client := platform(t, privateNetwork)
	f := newProject(t, client)
	pdb := blogTables(t, client, f)
	rc := &receiver{status: http.StatusInternalServerError}
	srv := httptest.NewServer(rc)
	t.Cleanup(srv.Close)
	deliverWebhooks(t, client)
	services.From(client.Context()).Webhooks.Backoff = []time.Duration{100 * time.Millisecond}

	base := "/api/v1/projects/" + f.project.Ref + "/webhooks"
	api := client.WithToken(f.service)
	id := int64(api.PostJSON(base, map[string]any{"url": srv.URL}).AssertCreated().JSON[map[string]any]()["id"].(float64))
	if _, err := pdb.Insert(client.Context(), "posts", []map[string]any{{"title": "Hello"}}, tursodb.Actor{Role: "service", Source: "rest"}); err != nil {
		t.Fatal(err)
	}
	deliverWebhooks(t, client)
	api.PatchJSON(base+"/"+itoa(id), map[string]any{"enabled": false}).AssertOK()
	time.Sleep(150 * time.Millisecond)
	deliverWebhooks(t, client)

	if n := len(rc.all()); n != 1 {
		t.Fatalf("a disabled webhook must not be retried, got %d requests", n)
	}
}
