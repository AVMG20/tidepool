package feature_test

import (
	"strings"
	"testing"

	"app/tursodb"
)

func TestColumnAccessFlagsKeepClientsAwayFromFields(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref
	rest := "/rest/v1/" + f.project.Ref + "/posts"

	api.PostJSON(base+"/tables", map[string]any{"name": "posts", "columns": []map[string]any{
		{"name": "title", "type": "text", "not_null": true},
		{"name": "slug", "type": "text", "read_only": true},
		{"name": "author_id", "type": "text"},
		{"name": "spam_score", "type": "real", "hidden": true},
	}}).AssertCreated().
		AssertJSONPath("columns.2.read_only", true).
		AssertJSONPath("columns.4.hidden", true)
	api.PatchJSON(base+"/tables/posts/columns/author_id", map[string]any{"read_only": true}).AssertOK().
		AssertJSONPath("columns.3.read_only", true).AssertJSONPath("columns.3.type", "TEXT")

	api.PostJSON(base+"/functions", map[string]any{"slug": "post-rules", "http": false, "hooks": []map[string]string{{"table": "posts", "event": "before_insert"}}, "source": `package main

import (
	"strings"

	"tidepool"
)

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	title, _ := w.New["title"].(string)
	w.New["slug"] = strings.ReplaceAll(strings.ToLower(title), " ", "-")
	if ctx.User.ID != "" {
		w.New["author_id"] = ctx.User.ID
	}
	w.New["spam_score"] = 0.5
	return nil
}
`}).AssertCreated().AssertJSONPath("build_error", nil)

	jwt := client.WithToken(f.anon).PostJSON("/auth/v1/"+f.project.Ref+"/signup", map[string]any{"email": "ada@example.com", "password": "hunter22"}).
		AssertCreated().JSON[map[string]any]()["access_token"].(string)
	user := client.WithToken(jwt)

	user.PostJSON(rest, map[string]any{"title": "Hi", "slug": "mine"}).
		AssertBadRequest().
		AssertJSONPath("error.code", "read_only_column").
		AssertJSONPath("error.message", "column slug is read-only; it is set by hooks or the service role")
	created := user.PostJSON(rest, map[string]any{"title": "Hello World"}).AssertCreated().
		AssertJSONPath("0.slug", "hello-world").
		AssertJSONMissingPath("0.spam_score").
		JSON[[]map[string]any]()
	if created[0]["author_id"] == nil {
		t.Fatal("the hook should set the read-only author_id")
	}
	user.PatchJSON(rest+"?id=eq.1", map[string]any{"author_id": "someone-else"}).AssertBadRequest().AssertJSONPath("error.code", "read_only_column")
	user.PatchJSON(rest+"?id=eq.1", map[string]any{"title": "Edited"}).AssertOK().AssertJSONMissingPath("0.spam_score")

	anon := client.WithToken(f.anon)
	anon.GetJSON(rest).AssertOK().AssertJSONPath("0.title", "Edited").AssertJSONMissingPath("0.spam_score")
	anon.GetJSON(rest + "?spam_score=gt.0").AssertBadRequest()
	anon.GetJSON(rest + "?order=spam_score.desc").AssertBadRequest()
	anon.GetJSON(rest + "?select=title,spam_score").AssertBadRequest()
	if doc := anon.GetJSON("/rest/v1/" + f.project.Ref + "/").AssertOK().Body; strings.Contains(doc, "spam_score") {
		t.Fatal("the client OpenAPI document mentions a hidden column")
	}

	api.GetJSON(rest).AssertOK().AssertJSONPath("0.spam_score", 0.5)
	api.GetJSON(rest+"?spam_score=gt.0").AssertOK().AssertJSONCount("", 1)
	api.PostJSON(rest, map[string]any{"title": "By the service", "slug": "custom"}).AssertCreated()

	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.anon}
	if text, _ := m.call("select_rows", map[string]any{"table": "posts"}); strings.Contains(text, "spam_score") {
		t.Fatalf("an anon MCP client sees a hidden column: %s", text)
	}

	api.PatchJSON(base+"/tables/posts/columns/spam_score", map[string]any{"name": "score"}).AssertOK().AssertJSONPath("columns.4.hidden", true)
	api.PatchJSON(base+"/tables/posts", map[string]any{"name": "articles"}).AssertOK().AssertJSONPath("columns.4.hidden", true)
	api.PatchJSON(base+"/tables/articles/columns/title", map[string]any{"type": "text", "not_null": false}).AssertOK().
		AssertJSONPath("columns.4.hidden", true).AssertJSONPath("columns.2.read_only", true)
	api.PatchJSON(base+"/tables/articles/columns/score", map[string]any{"hidden": false}).AssertOK().AssertJSONPath("columns.4.hidden", false)
	anon.GetJSON("/rest/v1/"+f.project.Ref+"/articles").AssertOK().AssertJSONPath("0.score", 0.5)
}

func TestRealtimeHidesHiddenColumnsFromClients(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	pdb := projectDB(t, client, f)
	ctx := client.Context()
	if _, err := pdb.CreateTable(ctx, tursodb.TableDef{Name: "notes", Columns: []tursodb.ColumnDef{{Name: "body", Type: tursodb.KindText}, {Name: "secret", Type: tursodb.KindText, Hidden: true}}}); err != nil {
		t.Fatal(err)
	}
	app := realtimeSocket(t, client, f, true)
	server := realtimeSocket(t, client, f)
	send(t, app, map[string]any{"type": "subscribe", "id": "n", "table": "notes"})
	expect(t, app, "ack", nil)
	send(t, app, map[string]any{"type": "subscribe", "id": "oracle", "table": "notes", "filter": "secret=eq.psst"})
	expect(t, app, "ack", nil)
	send(t, server, map[string]any{"type": "subscribe", "id": "n", "table": "notes"})
	expect(t, server, "ack", nil)

	if _, err := pdb.Insert(ctx, "notes", []map[string]any{{"body": "hi", "secret": "psst"}}, tursodb.Actor{Role: "service", Source: "rest"}); err != nil {
		t.Fatal(err)
	}
	got := expect(t, app, "change", nil)
	if got["id"] != "n" {
		t.Fatalf("a client's filter on a hidden column matched: %v", got)
	}
	if rec := got["change"].(map[string]any)["record"].(map[string]any); rec["secret"] != nil || rec["body"] != "hi" {
		t.Fatalf("a client got a hidden column: %v", rec)
	}
	if rec := expect(t, server, "change", nil)["change"].(map[string]any)["record"].(map[string]any); rec["secret"] != "psst" {
		t.Fatalf("the service role should see every column: %v", rec)
	}
}
