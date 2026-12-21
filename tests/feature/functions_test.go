package feature_test

import (
	"slices"
	"strings"
	"testing"

	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/functions"
	"app/models"
	"app/services"
	"app/tursodb"
)

const commentsHook = `package main

import (
	"strings"

	"tidepool"
)

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	post, err := ctx.DB.First("SELECT public FROM posts WHERE id = ?", w.New["post_id"])
	if err != nil {
		return err
	}
	if post == nil || post["public"] != int64(1) {
		return tidepool.Reject(422, "comments can only be added to public posts")
	}
	body, _ := w.New["body"].(string)
	w.New["body"] = strings.ToUpper(strings.TrimSpace(body))
	ctx.Log("accepted comment on", w.New["post_id"])
	return nil
}
`

func TestSavingAFunctionValidatesItsSource(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	base := "/api/v1/projects/" + f.project.Ref + "/functions"

	client.PostJSON(base, map[string]any{"slug": "hello"}).AssertUnauthorized()
	client.WithToken(f.anon).PostJSON(base, map[string]any{"slug": "hello"}).AssertForbidden()

	api := client.WithToken(f.service)
	api.PostJSON(base, map[string]any{"slug": "hello"}).AssertCreated().
		AssertJSONPath("slug", "hello").AssertJSONPath("build_error", nil).AssertJSONPath("version", 1)
	api.PostJSON(base, map[string]any{"slug": "hello"}).AssertConflict()
	api.PostJSON(base, map[string]any{"slug": "Bad Slug"}).AssertBadRequest()

	api.PostJSON(base, map[string]any{"slug": "broken", "source": "package main\n\nfunc Handle( {"}).AssertCreated().
		AssertJSONPathWhere("build_error", func(msg string) bool { return strings.Contains(msg, "3:") })
	api.PostJSON(base, map[string]any{"slug": "shell", "source": "package main\n\nimport \"os\"\n\nfunc Handle() {}"}).AssertCreated().
		AssertJSONPathWhere("build_error", func(msg string) bool { return strings.Contains(msg, `import "os" is not allowed`) })
	api.PostJSON(base, map[string]any{"slug": "typed", "source": "package main\n\nimport \"tidepool\"\n\nfunc Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) { return 1 + \"a\", nil }"}).AssertCreated().
		AssertJSONPathWhere("build_error", func(msg string) bool { return msg != "" })
	api.PostJSON(base, map[string]any{"slug": "hookless", "http": false, "hooks": []map[string]string{{"table": "posts", "event": "before_insert"}}, "source": "package main\n\nfunc Other() {}"}).AssertCreated().
		AssertJSONPathWhere("build_error", func(msg string) bool { return strings.Contains(msg, "func Hook") })

	api.PatchJSON(base+"/broken", map[string]any{"source": "package main\n\nimport \"tidepool\"\n\nfunc Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) { return \"ok\", nil }"}).AssertOK().
		AssertJSONPath("build_error", nil).AssertJSONPath("version", 2)
	api.GetJSON(base).AssertOK().AssertJSONCount("", 5)
	api.DeleteJSON(base + "/typed").AssertNoContent()
	api.GetJSON(base + "/typed").AssertNotFound()
}

func TestHTTPFunctionsAnswerRequests(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref
	url := "/functions/v1/" + f.project.Ref

	api.PostJSON(base+"/functions", map[string]any{"slug": "hello"}).AssertCreated()
	client.GetJSON(url + "/hello").AssertUnauthorized()
	client.WithToken(f.anon).GetJSON(url + "/hello?name=Ada").AssertOK().AssertExactJSON(map[string]any{"message": "Hello, Ada!"})
	client.WithToken(f.anon).PostJSON(url+"/hello", map[string]any{"name": "Grace"}).AssertOK().AssertJSONPath("message", "Hello, Grace!")
	client.WithToken(f.anon).GetJSON(url + "/missing").AssertNotFound()

	api.PutJSON(base+"/secrets/GREETING", map[string]any{"value": "Ahoy"}).AssertOK().AssertJSONMissingPath("value")
	api.GetJSON(base+"/secrets").AssertOK().AssertJSONCount("", 1).AssertJSONPath("0.name", "GREETING")
	api.PostJSON(base+"/functions", map[string]any{"slug": "echo", "public": true, "source": `package main

import "tidepool"

func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {
	switch req.Path {
	case "/teapot":
		return tidepool.JSON(418, map[string]any{"short": true}), nil
	case "/reject":
		return nil, tidepool.Reject(403, "nope")
	case "/panic":
		var m map[string]int
		m["x"] = 1
	case "/text":
		return "plain", nil
	}
	ctx.Log("echo", req.Method, req.Path)
	return map[string]any{"greeting": ctx.Env("GREETING"), "role": ctx.User.Role, "path": req.Path, "q": req.Query["q"]}, nil
}
`}).AssertCreated().AssertJSONPath("build_error", nil)

	client.GetJSON(url + "/echo/a/b?q=1").AssertOK().
		AssertExactJSON(map[string]any{"greeting": "Ahoy", "role": "anon", "path": "/a/b", "q": "1"})
	client.WithToken(f.service).GetJSON(url+"/echo").AssertOK().AssertJSONPath("role", "service")
	client.GetJSON(url+"/echo/teapot").AssertStatus(418).AssertJSONPath("short", true)
	client.GetJSON(url+"/echo/reject").AssertForbidden().AssertJSONPath("error.message", "nope").AssertJSONPath("error.code", "rejected")
	client.GetJSON(url+"/echo/panic").AssertInternalServerError().
		AssertJSONPathWhere("error.message", func(msg string) bool { return strings.Contains(msg, "nil map") })
	client.Get(url+"/echo/text").AssertOK().AssertHeader("Content-Type", "text/plain; charset=utf-8")

	api.GetJSON(base+"/functions/echo/logs").AssertOK().
		AssertJSONPathWhere("", func(logs []any) bool { return len(logs) >= 6 })
	client.AssertDatabaseHas("function_logs", db.Values{"trigger": "http", "level": "log", "message": "echo GET /a/b"})
	client.AssertDatabaseHas("function_logs", db.Values{"trigger": "http", "level": "error", "status": 403})

	api.PostJSON(base+"/functions/echo/invoke", map[string]any{"method": "POST", "path": "/x", "body": map[string]any{"a": 1}}).AssertOK().
		AssertJSONPath("status", 200).AssertJSONPath("body.path", "/x").AssertJSONPath("body.role", "service").
		AssertJSONPath("logs.0", "echo POST /x")

	api.PatchJSON(base+"/functions/echo", map[string]any{"enabled": false}).AssertOK()
	client.GetJSON(url + "/echo").AssertNotFound()
}

func TestBeforeHooksRejectAndChangeWrites(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ctx := client.Context()
	pdb := blogTables(t, client, f)

	client.WithToken(f.service).PostJSON("/api/v1/projects/"+f.project.Ref+"/functions", map[string]any{
		"slug":   "comment-rules",
		"http":   false,
		"hooks":  []map[string]string{{"table": "comments", "event": "before_insert"}},
		"source": commentsHook,
	}).AssertCreated().AssertJSONPath("build_error", nil)

	actor := tursodb.Actor{Role: "authenticated", UserID: "u1", Source: "rest"}
	_, err := pdb.Insert(ctx, "comments", []map[string]any{{"post_id": 2, "body": "hi"}}, actor)
	rejected, ok := tursodb.IsRejected(err)
	if !ok || rejected.Status != 422 || rejected.Message != "comments can only be added to public posts" {
		t.Fatalf("want a 422 rejection, got %v", err)
	}

	rows, err := pdb.Insert(ctx, "comments", []map[string]any{{"post_id": 1, "body": "  nice post "}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if rows[0]["body"] != "NICE POST" {
		t.Fatalf("the hook should change the body, got %#v", rows[0])
	}
	client.AssertDatabaseHas("function_logs", db.Values{"trigger": "before_insert", "level": "log", "message": "accepted comment on 1"})

	client.WithToken(f.service).PostJSON("/rest/v1/"+f.project.Ref+"/comments", map[string]any{"post_id": 2, "body": "x"}).
		AssertUnprocessable().AssertJSONPath("error.message", "comments can only be added to public posts")

	client.WithToken(f.service).PostJSON("/api/v1/projects/"+f.project.Ref+"/functions/comment-rules/invoke", map[string]any{
		"event": "before_insert", "new": map[string]any{"post_id": 1, "body": "test"},
	}).AssertOK().AssertJSONPath("accepted", true).AssertJSONPath("new.body", "TEST")
	client.WithToken(f.service).PostJSON("/api/v1/projects/"+f.project.Ref+"/functions/comment-rules/invoke", map[string]any{
		"event": "before_insert", "table": "comments", "new": map[string]any{"post_id": 2},
	}).AssertOK().AssertJSONPath("accepted", false).AssertJSONPath("status", 422)
}

func TestOnHooksRunAfterCommit(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ctx := client.Context()
	pdb := blogTables(t, client, f)

	client.WithToken(f.service).PostJSON("/api/v1/projects/"+f.project.Ref+"/functions", map[string]any{
		"slug":  "audit",
		"http":  false,
		"hooks": []map[string]string{{"table": "posts", "event": "on_insert"}, {"table": "posts", "event": "on_delete"}},
		"source": `package main

import "tidepool"

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	title, _ := w.New["title"].(string)
	if w.Op == "delete" {
		title, _ = w.Old["title"].(string)
	}
	_, err := ctx.DB.Insert("audit", map[string]any{"action": w.Phase + " " + w.Op + ":" + title})
	return err
}
`,
	}).AssertCreated().AssertJSONPath("build_error", nil)

	if _, err := pdb.Insert(ctx, "posts", []map[string]any{{"title": "Third", "public": true}}, tursodb.Actor{Role: "service", Source: "rest"}); err != nil {
		t.Fatal(err)
	}
	if _, err := pdb.Delete(ctx, "posts", []tursodb.Filter{{Column: "title", Op: "eq", Value: "First"}}, tursodb.Actor{Role: "service", Source: "rest"}); err != nil {
		t.Fatal(err)
	}
	if rows, _, _ := pdb.Select(ctx, "audit", tursodb.Query{}); len(rows) != 0 {
		t.Fatalf("on hooks run after commit, not during the write: %v", rows)
	}
	if err := client.Tick("functions:on-hooks"); err != nil {
		t.Fatal(err)
	}

	rows, _, err := pdb.Select(ctx, "audit", tursodb.Query{})
	if err != nil {
		t.Fatal(err)
	}
	actions := map[any]bool{}
	for _, r := range rows {
		actions[r["action"]] = true
	}
	if len(rows) != 2 || !actions["on insert:Third"] || !actions["on delete:First"] {
		t.Fatalf("on hooks should audit the writes, got %v", rows)
	}
	client.AssertDatabaseHas("function_logs", db.Values{"trigger": "on_insert", "level": "info"})
}

func TestFunctionPagesRender(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	blogTables(t, client, f)
	if _, err := services.From(client.Context()).Functions.Create(client.Context(), &f.project, functions.Input{Slug: new("hello")}); err != nil {
		t.Fatal(err)
	}
	page := client.ActingAs(&f.user)
	appURL := config.From(client.Context()).App.URL

	page.Get("/project/"+f.project.Ref+"/functions").AssertOK().AssertInertia("Project/Functions/Index").
		AssertPropCount("functions", 1).AssertPropCount("secrets", 0).AssertPropCount("hooks", 0).AssertPropCount("templates", len(functions.Templates))
	edit := page.Get("/project/"+f.project.Ref+"/functions/hello").AssertOK().AssertInertia("Project/Functions/Edit").
		AssertProp("function.slug", "hello").AssertPropCount("tables", 4)
	if !strings.HasPrefix(edit.Prop[string]("sdk"), "# Tidepool functions SDK") {
		t.Fatal("the edit page needs the SDK reference")
	}
	page.Get("/project/" + f.project.Ref + "/functions/missing").AssertNotFound()
	page.Get("/project/"+f.project.Ref+"/webhooks").AssertOK().AssertInertia("Project/Webhooks").AssertPropCount("webhooks", 0)
	page.Get("/project/"+f.project.Ref+"/realtime").AssertOK().AssertInertia("Project/Realtime").
		AssertProp("realtime_url", "ws://"+strings.TrimPrefix(appURL, "http://")+"/realtime/v1/"+f.project.Ref)
	page.Get("/project/"+f.project.Ref+"/mcp").AssertOK().AssertInertia("Project/Mcp").
		AssertProp("mcp_url", appURL+"/mcp/"+f.project.Ref).AssertProp("account_mcp_url", appURL+"/mcp")
}

// blogTables creates posts (two rows, the first public), comments and audit.
func blogTables(t *testing.T, client *laraveltest.Client, f fixture) *tursodb.DB {
	t.Helper()
	ctx := client.Context()
	pdb := projectDB(t, client, f)
	for _, def := range []tursodb.TableDef{
		{Name: "posts", Columns: []tursodb.ColumnDef{{Name: "title", Type: tursodb.KindText}, {Name: "public", Type: tursodb.KindBoolean}}},
		{Name: "comments", Columns: []tursodb.ColumnDef{{Name: "post_id", Type: tursodb.KindInteger}, {Name: "body", Type: tursodb.KindText}}},
		{Name: "audit", Columns: []tursodb.ColumnDef{{Name: "action", Type: tursodb.KindText}}},
	} {
		if _, err := pdb.CreateTable(ctx, def); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pdb.Run(ctx, "INSERT INTO posts (title, public) VALUES ('First', 1), ('Draft', 0)", nil, "sql"); err != nil {
		t.Fatal(err)
	}
	return pdb
}

func TestFunctionsCannotHangOnLoad(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)

	client.WithToken(f.service).PostJSON("/api/v1/projects/"+f.project.Ref+"/functions", map[string]any{
		"slug":   "spin",
		"source": "package main\n\nimport \"tidepool\"\n\nvar n = func() int { for {} }()\n\nfunc Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) { return n, nil }",
	}).AssertCreated().AssertJSONPathWhere("build_error", func(msg string) bool { return strings.Contains(msg, "took longer") })
}

const rememberSource = `package main

import "tidepool"

var last string

func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {
	if v := req.Query["set"]; v != "" {
		last = v
	}
	return last, nil
}
`

func TestProjectsWithTheSameSourceDoNotShareState(t *testing.T) {
	client := platform(t)
	a, b := newProject(t, client), newProject(t, client)
	for _, f := range []fixture{a, b} {
		client.WithToken(f.service).PostJSON("/api/v1/projects/"+f.project.Ref+"/functions", map[string]any{"slug": "remember", "public": true, "source": rememberSource}).
			AssertCreated().AssertJSONPath("build_error", nil)
	}

	client.Get("/functions/v1/" + a.project.Ref + "/remember?set=secret").AssertOK().AssertSee("secret")
	client.Get("/functions/v1/" + a.project.Ref + "/remember").AssertOK().AssertSee("secret")
	if body := client.Get("/functions/v1/" + b.project.Ref + "/remember").AssertOK().Body; body != "" {
		t.Fatalf("another project's package variables leaked: %q", body)
	}
}

func TestFunctionsCannotSetTheDashboardsCookies(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	client.WithToken(f.service).PostJSON("/api/v1/projects/"+f.project.Ref+"/functions", map[string]any{"slug": "cookie", "public": true, "source": `package main

import "tidepool"

func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {
	return &tidepool.Response{Status: 200, Headers: map[string]string{"set-cookie": "session=attacker", "Clear-Site-Data": "\"cookies\"", "X-Kept": "yes"}, Body: "ok"}, nil
}
`}).AssertCreated().AssertJSONPath("build_error", nil)

	client.Get("/functions/v1/"+f.project.Ref+"/cookie").AssertOK().
		AssertHeader("X-Kept", "yes").AssertHeaderMissing("Set-Cookie").AssertHeaderMissing("Clear-Site-Data")
}

func TestFunctionLogsAreCapped(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ctx := client.Context()
	client.WithToken(f.service).PostJSON("/api/v1/projects/"+f.project.Ref+"/functions", map[string]any{"slug": "noisy", "public": true, "source": `package main

import (
	"errors"
	"strings"

	"tidepool"
)

func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {
	for i := 0; i < 100; i++ {
		ctx.Log(strings.Repeat("x", 1<<20))
	}
	return nil, errors.New(strings.Repeat("e", 1<<20))
}
`}).AssertCreated().AssertJSONPath("build_error", nil)

	client.Get("/functions/v1/" + f.project.Ref + "/noisy").AssertInternalServerError()
	logs, err := model.Query[models.FunctionLog]().WhereEq("project_id", f.project.ID).Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, l := range logs {
		if len(l.Message) > 4<<10+len("…") {
			t.Fatalf("a %s row of %d bytes was stored", l.Level, len(l.Message))
		}
		if l.Level == "log" {
			total += len(l.Message)
		}
	}
	if total == 0 || total > 16<<10+len("…") {
		t.Fatalf("want the run's lines capped at 16 KiB, got %d bytes in %d rows", total, len(logs))
	}
}

func TestFunctionLogsKeepTheNewestRuns(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ctx := client.Context()
	fn, err := services.From(ctx).Functions.Create(ctx, &f.project, functions.Input{Slug: new("chatty"), Public: new(true), Source: new(`package main

import "tidepool"

func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {
	ctx.Log("one")
	ctx.Log("two")
	return "ok", nil
}
`)})
	if err != nil {
		t.Fatal(err)
	}

	var rows []models.FunctionLog
	for range 600 {
		for _, level := range []string{"log", "log", "info"} {
			rows = append(rows, models.FunctionLog{ProjectID: f.project.ID, FunctionID: fn.ID, Trigger: "http", Level: level, Message: "old"})
		}
	}
	for chunk := range slices.Chunk(rows, 300) {
		if err := model.CreateMany(ctx, chunk); err != nil {
			t.Fatal(err)
		}
	}

	runs := func() int {
		n, err := model.Query[models.FunctionLog]().WhereEq("function_id", fn.ID).WhereIn("level", []string{"info", "error"}).Count(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	// Logs are trimmed after one call in twenty, at random.
	for i := 0; runs() > 500 && i < 400; i++ {
		client.Get("/functions/v1/" + f.project.Ref + "/chatty").AssertOK()
	}
	if n := runs(); n != 500 {
		t.Fatalf("want the newest 500 runs kept, got %d", n)
	}
	client.AssertDatabaseHas("function_logs", db.Values{"function_id": fn.ID, "level": "log", "message": "two"})
}
