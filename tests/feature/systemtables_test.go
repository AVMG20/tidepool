package feature_test

import (
	"strings"
	"testing"

	"app/tursodb"
)

func TestAdminsReadSystemTables(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	app, api := client.WithToken(f.anon), client.WithToken(f.service)
	tables, rest := "/api/v1/projects/"+f.project.Ref+"/tables", "/rest/v1/"+f.project.Ref

	app.PostJSON("/auth/v1/"+f.project.Ref+"/signup", map[string]any{"email": "ada@example.com", "password": "hunter22"}).AssertCreated()
	signIn(t, app, f, "ada@example.com")

	client.ActingAs(&f.user).Get("/project/"+f.project.Ref+"/editor/_tp_sessions").AssertOK().
		AssertProp("table.name", "_tp_sessions").AssertProp("table.system", true)
	for _, listed := range api.GetJSON(tables).AssertOK().JSON[[]map[string]any]() {
		if strings.HasPrefix(listed["name"].(string), "_tp_") {
			t.Fatalf("a system table is listed among the project's: %v", listed["name"])
		}
	}
	api.GetJSON(tables+"?system=true").AssertOK().AssertJSONCount("", 5).AssertJSONPath("4.name", "_tp_users")
	api.GetJSON(tables+"/_tp_users").AssertOK().AssertJSONPath("system", true)

	api.GetJSON(rest+"/_tp_users?select=email,password_hash").AssertOK().AssertJSONCount("", 1).
		AssertJSONPath("0.email", "ada@example.com").AssertJSONPath("0.password_hash", tursodb.SecretMask)
	api.GetJSON(rest+"/_tp_sessions?order=created_at.desc&count=exact").AssertOK().AssertJSONCount("", 2).
		AssertHeader("X-Total-Count", "2").AssertJSONPath("0.token_hash", tursodb.SecretMask)

	// A filter or order on a secret would tell its value bit by bit.
	api.GetJSON(rest + "/_tp_users?password_hash=like.$2*").AssertBadRequest()
	api.GetJSON(rest + "/_tp_users?order=password_hash").AssertBadRequest()
	api.GetJSON(rest + "/_tp_users?select=email,users(id)").AssertBadRequest()

	api.PostJSON(rest+"/_tp_users", map[string]any{"email": "eve@example.com"}).AssertNotFound()
	api.PatchJSON(rest+"/_tp_users?id=eq.x", map[string]any{"email": "eve@example.com"}).AssertNotFound()
	api.DeleteJSON(rest + "/_tp_sessions?user_id=eq.x").AssertNotFound()
	api.DeleteJSON(tables + "/_tp_sessions").AssertNotFound()

	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.service}
	if got := m.ok("list_tables", map[string]any{"system": true}).([]any); len(got) != 5 {
		t.Fatalf("list_tables should list 5 system tables, got %d", len(got))
	}
	if got := m.ok("select_rows", map[string]any{"table": "_tp_sessions"}).(map[string]any)["rows"].([]any); len(got) != 2 {
		t.Fatalf("select_rows should read both sessions, got %v", got)
	}
}

func TestClientsNeverReadSystemTables(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	app := client.WithToken(f.anon)
	app.PostJSON("/auth/v1/"+f.project.Ref+"/signup", map[string]any{"email": "ada@example.com", "password": "hunter22"}).AssertCreated()
	jwt := signIn(t, app, f, "ada@example.com")["access_token"].(string)
	service := client.WithToken(f.service)
	service.PostJSON("/api/v1/projects/"+f.project.Ref+"/tables", map[string]any{"name": "todos", "columns": []map[string]any{{"name": "title", "type": "text"}}}).AssertCreated()
	reader := client.WithToken(accountToken(t, client, f.user)).
		PostJSON("/api/v1/projects/"+f.project.Ref+"/tokens", map[string]any{"name": "Reader", "role": "service", "scopes": []string{"data:read"}}).
		AssertCreated().JSON[map[string]any]()["secret"].(string)

	for token, refused := range map[string]int{f.anon: 403, jwt: 401, reader: 403} {
		c := client.WithToken(token)
		for _, table := range []string{"_tp_users", "_tp_sessions", "_tp_identities", "_tp_auth_codes", "_tp_column_meta"} {
			c.GetJSON("/rest/v1/" + f.project.Ref + "/" + table).AssertNotFound()
			c.GetJSON("/rest/v1/" + f.project.Ref + "/todos?select=*," + table + "(*)").AssertStatus(400)
		}
		c.GetJSON("/api/v1/projects/" + f.project.Ref + "/tables?system=true").AssertStatus(refused)
	}
	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: reader}
	for tool, args := range map[string]map[string]any{
		"list_tables":    {"system": true},
		"describe_table": {"table": "_tp_users"},
		"select_rows":    {"table": "_tp_users"},
	} {
		if text, failed := m.call(tool, args); !failed {
			t.Errorf("%s gave a data:read key a system table: %s", tool, text)
		}
	}
}
