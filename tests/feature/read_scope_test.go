package feature_test

import (
	"strings"
	"testing"

	"github.com/coder/websocket"
	"go.laravel.com/laraveltest"

	"app/models"
	"app/projects"
	"app/tursodb"
)

// endUser creates an end user and returns their access token and id.
func endUser(t *testing.T, client *laraveltest.Client, f fixture, email string) (string, string) {
	t.Helper()
	session := client.WithToken(f.anon).PostJSON("/auth/v1/"+f.project.Ref+"/signup", map[string]any{"email": email, "password": "hunter22"}).
		AssertCreated().JSON[map[string]any]()
	return session["access_token"].(string), session["user"].(map[string]any)["id"].(string)
}

func TestOwnerColumnKeepsEachUsersRowsToThemselves(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref
	rest := "/rest/v1/" + f.project.Ref + "/todos"

	api.PostJSON(base+"/tables", map[string]any{"name": "todos", "columns": []map[string]any{
		{"name": "title", "type": "text"},
		{"name": "user_id", "type": "uuid"},
		{"name": "embedding", "type": "vector", "dimensions": 2},
	}}).AssertCreated()
	api.PatchJSON(base+"/tables/todos/columns/title", map[string]any{"owner": true}).AssertOK().AssertJSONPath("columns.1.owner", true)
	api.PatchJSON(base+"/tables/todos/columns/user_id", map[string]any{"owner": true}).AssertBadRequest()
	api.PatchJSON(base+"/tables/todos/columns/embedding", map[string]any{"owner": false}).AssertOK()
	api.PatchJSON(base+"/tables/todos/columns/title", map[string]any{"owner": false}).AssertOK()
	api.PatchJSON(base+"/tables/todos/columns/user_id", map[string]any{"owner": true}).AssertOK().
		AssertJSONPath("columns.2.owner", true).AssertJSONPath("columns.1.owner", false)

	adaJWT, adaID := endUser(t, client, f, "ada@example.com")
	bobJWT, _ := endUser(t, client, f, "bob@example.com")
	// An anon key that may write, to show the owner column still refuses it.
	_, anonWriter, err := projects.CreateToken(client.Context(), &f.project, projects.NewToken{Name: "writer", Role: models.RoleAnon, Scopes: []string{models.ScopeDataRead, models.ScopeDataWrite}})
	if err != nil {
		t.Fatal(err)
	}
	ada, bob, anon := client.WithToken(adaJWT), client.WithToken(bobJWT), client.WithToken(anonWriter)

	ada.PostJSON(rest, []map[string]any{{"title": "ada 1", "embedding": []float64{1, 0}}, {"title": "ada 2", "embedding": []float64{0, 1}}}).
		AssertCreated().AssertJSONPath("0.user_id", adaID)
	bob.PostJSON(rest, map[string]any{"title": "bob 1", "embedding": []float64{1, 0}}).AssertCreated()
	bob.PostJSON(rest, map[string]any{"title": "bob 2", "user_id": adaID}).AssertBadRequest().AssertJSONPath("error.code", "read_only_column")
	anon.PostJSON(rest, map[string]any{"title": "anon"}).AssertUnauthorized().
		AssertJSONPathWhere("error.message", func(m string) bool { return strings.HasPrefix(m, "sign in to change todos") })

	ada.GetJSON(rest+"?count=exact").AssertOK().AssertJSONCount("", 2).AssertHeader("X-Total-Count", "2")
	bob.GetJSON(rest+"?order=id.desc").AssertOK().AssertJSONCount("", 1).AssertJSONPath("0.title", "bob 1")
	bob.GetJSON(rest+"/nearest?column=embedding&vector=[1,0]&k=5&select=title").AssertOK().AssertJSONCount("", 1).AssertJSONPath("0.title", "bob 1")
	anon.GetJSON(rest).AssertOK().AssertJSONCount("", 0)
	anon.GetJSON(rest+"?title=eq.bob%201&id=not.in.()").AssertOK().AssertJSONCount("", 0)
	api.GetJSON(rest+"?title=eq.bob%201&id=not.in.()").AssertOK().AssertJSONCount("", 1)
	api.GetJSON(rest).AssertOK().AssertJSONCount("", 3)

	bob.PatchJSON(rest+"?id=eq.1", map[string]any{"title": "hacked"}).AssertOK().AssertJSONCount("", 0)
	bob.DeleteJSON(rest+"?id=gt.0").AssertOK().AssertJSONCount("", 1).AssertJSONPath("0.title", "bob 1")
	anon.DeleteJSON(rest + "?id=gt.0").AssertUnauthorized()
	ada.PatchJSON(rest+"?id=eq.1", map[string]any{"title": "ada 1 done"}).AssertOK().AssertJSONCount("", 1)
	api.GetJSON(rest+"?order=id").AssertOK().AssertJSONCount("", 2).AssertJSONPath("0.title", "ada 1 done")

	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.service}
	if text, isErr := m.call("set_column_access", map[string]any{"table": "todos", "column": "user_id", "owner": false}); isErr {
		t.Fatalf("set_column_access should clear the owner flag: %s", text)
	}
	anon.GetJSON(rest).AssertOK().AssertJSONCount("", 2)
}

const postsScopeHook = `package main

import "tidepool"

// Posts are visible if public or yours.
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	if ctx.User.ID == "" {
		w.Where("public", true)
		return nil
	}
	w.Or(tidepool.Eq("public", true), tidepool.Eq("user_id", ctx.User.ID))
	return nil
}
`

func TestBeforeSelectHooksScopeClientReads(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref
	rest := "/rest/v1/" + f.project.Ref

	for _, table := range []map[string]any{
		{"name": "posts", "columns": []map[string]any{{"name": "title", "type": "text"}, {"name": "public", "type": "boolean"}, {"name": "user_id", "type": "text", "hidden": true}}},
		{"name": "secrets", "columns": []map[string]any{{"name": "body", "type": "text"}}},
		{"name": "broken", "columns": []map[string]any{{"name": "body", "type": "text"}}},
	} {
		api.PostJSON(base+"/tables", table).AssertCreated()
	}
	_, bobID := endUser(t, client, f, "bob@example.com")
	bobJWT := client.WithToken(f.anon).PostJSON("/auth/v1/"+f.project.Ref+"/token", map[string]any{"email": "bob@example.com", "password": "hunter22"}).
		AssertOK().JSON[map[string]any]()["access_token"].(string)
	api.PostJSON(rest+"/posts", []map[string]any{
		{"title": "ada public", "public": true, "user_id": "ada"},
		{"title": "ada draft", "public": false, "user_id": "ada"},
		{"title": "bob draft", "public": false, "user_id": bobID},
	}).AssertCreated()
	api.PostJSON(rest+"/secrets", map[string]any{"body": "psst"}).AssertCreated()
	api.PostJSON(rest+"/broken", map[string]any{"body": "x"}).AssertCreated()

	api.PostJSON(base+"/functions", map[string]any{"slug": "posts-visible", "http": false, "hooks": []map[string]string{{"table": "posts", "event": "before_select"}}, "source": postsScopeHook}).
		AssertCreated().AssertJSONPath("build_error", nil)
	api.PostJSON(base+"/functions", map[string]any{"slug": "members-only", "http": false, "hooks": []map[string]string{{"table": "secrets", "event": "before_select"}}, "source": `package main

import "tidepool"

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	if ctx.User.ID == "" {
		return tidepool.Reject(401, "sign in to read secrets")
	}
	return nil
}
`}).AssertCreated()
	api.PostJSON(base+"/functions", map[string]any{"slug": "typo", "http": false, "hooks": []map[string]string{{"table": "broken", "event": "before_select"}}, "source": `package main

import "tidepool"

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	w.Filter("bodyy", "eq", "x")
	return nil
}
`}).AssertCreated()
	api.GetJSON(base+"/hooks").AssertOK().AssertJSONPath("0.event", "before_select").AssertJSONPath("0.phase", "before").AssertJSONPath("0.op", "select")

	bob, anon := client.WithToken(bobJWT), client.WithToken(f.anon)
	bob.GetJSON(rest+"/posts?order=id&count=exact").AssertOK().AssertJSONCount("", 2).AssertHeader("X-Total-Count", "2").
		AssertJSONPath("0.title", "ada public").AssertJSONPath("1.title", "bob draft").AssertJSONMissingPath("0.user_id")
	bob.GetJSON(rest+"/posts?public=eq.false").AssertOK().AssertJSONCount("", 1).AssertJSONPath("0.title", "bob draft")
	bob.GetJSON(rest+"/posts?limit=1&offset=1&order=id").AssertOK().AssertJSONCount("", 1).AssertJSONPath("0.title", "bob draft")
	anon.GetJSON(rest+"/posts").AssertOK().AssertJSONCount("", 1).AssertJSONPath("0.title", "ada public")
	api.GetJSON(rest+"/posts").AssertOK().AssertJSONCount("", 3)

	bob.PatchJSON(rest+"/posts?title=eq.ada%20draft", map[string]any{"title": "mine now"}).AssertOK().AssertJSONCount("", 0)
	bob.DeleteJSON(rest+"/posts?public=eq.false").AssertOK().AssertJSONCount("", 1).AssertJSONPath("0.title", "bob draft")
	api.GetJSON(rest+"/posts?title=eq.ada%20draft").AssertOK().AssertJSONCount("", 1)

	anon.GetJSON(rest+"/secrets").AssertUnauthorized().AssertJSONPath("error.message", "sign in to read secrets")
	bob.GetJSON(rest+"/secrets").AssertOK().AssertJSONCount("", 1)
	anon.GetJSON(rest+"/broken").AssertStatus(500).
		AssertJSONPathWhere("error.message", func(m string) bool { return strings.Contains(m, "typo") && strings.Contains(m, `"bodyy"`) })

	api.PostJSON(base+"/functions/posts-visible/invoke", map[string]any{"event": "before_select", "table": "posts", "user": map[string]any{"role": "authenticated", "id": "u1"}}).
		AssertOK().AssertJSONPath("accepted", true).
		AssertJSONPath("scope.0.0.column", "public").AssertJSONPath("scope.0.1.column", "user_id").AssertJSONPath("scope.0.1.value", "u1")
}

func TestRealtimeOnlyDeliversChangesInTheReadScope(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	pdb := projectDB(t, client, f)
	ctx := client.Context()
	api := client.WithToken(f.service)
	if _, err := pdb.CreateTable(ctx, tursodb.TableDef{Name: "todos", Columns: []tursodb.ColumnDef{{Name: "title", Type: tursodb.KindText}, {Name: "user_id", Type: tursodb.KindText, Owner: true}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := pdb.CreateTable(ctx, tursodb.TableDef{Name: "secrets", Columns: []tursodb.ColumnDef{{Name: "body", Type: tursodb.KindText}}}); err != nil {
		t.Fatal(err)
	}
	api.PostJSON("/api/v1/projects/"+f.project.Ref+"/functions", map[string]any{"slug": "members-only", "http": false, "hooks": []map[string]string{{"table": "secrets", "event": "before_select"}}, "source": `package main

import "tidepool"

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	if ctx.User.ID == "" {
		return tidepool.Reject(401, "sign in to read secrets")
	}
	return nil
}
`}).AssertCreated()

	ada := realtimeSocketAs(t, client, f, tursodb.Actor{Role: "authenticated", UserID: "ada", Source: "realtime"})
	server := realtimeSocket(t, client, f)
	anon := realtimeSocket(t, client, f, true)
	send(t, ada, map[string]any{"type": "subscribe", "id": "mine", "table": "todos"})
	expect(t, ada, "ack", nil)
	send(t, ada, map[string]any{"type": "subscribe", "id": "everything", "table": "*"})
	expect(t, ada, "ack", nil)
	send(t, server, map[string]any{"type": "subscribe", "id": "all", "table": "todos"})
	expect(t, server, "ack", nil)
	send(t, anon, map[string]any{"type": "subscribe", "id": "s", "table": "secrets"})
	expect(t, anon, "error", func(m map[string]any) bool { return m["id"] == "s" && m["message"] == "sign in to read secrets" })

	service := tursodb.Actor{Role: "service", Source: "rest"}
	if _, err := pdb.Insert(ctx, "todos", []map[string]any{{"title": "bob's", "user_id": "bob"}}, service); err != nil {
		t.Fatal(err)
	}
	if _, err := pdb.Insert(ctx, "todos", []map[string]any{{"title": "ada's", "user_id": "ada"}}, service); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"everything", "mine"} {
		got := expect(t, ada, "change", func(m map[string]any) bool { return m["id"] == id })
		if rec := got["change"].(map[string]any)["record"].(map[string]any); rec["title"] != "ada's" {
			t.Fatalf("ada should only get her own todo, got %v", got)
		}
	}
	if got := expect(t, server, "change", nil); got["change"].(map[string]any)["record"].(map[string]any)["title"] != "bob's" {
		t.Fatalf("the service role gets every change, got %v", got)
	}

	if _, err := pdb.Update(ctx, "todos", []tursodb.Filter{{Column: "title", Op: "eq", Value: "ada's"}}, map[string]any{"title": "now bob's", "user_id": "bob"}, service); err != nil {
		t.Fatal(err)
	}
	got := expect(t, ada, "change", func(m map[string]any) bool { return m["id"] == "mine" })
	change := got["change"].(map[string]any)
	if change["type"] != "UPDATE" || change["record"] != nil || change["old_record"].(map[string]any)["title"] != "ada's" {
		t.Fatalf("a row leaving ada's scope should arrive without its new values, got %v", change)
	}

	if _, err := pdb.Run(ctx, "UPDATE todos SET title = 'bulk'", nil, "sql"); err != nil {
		t.Fatal(err)
	}
	if got := expect(t, ada, "change", func(m map[string]any) bool { return m["id"] == "mine" }); got["change"].(map[string]any)["record"] != nil {
		t.Fatalf("a raw SQL change has no record, got %v", got)
	}
	anon.Close(websocket.StatusNormalClosure, "")
}
