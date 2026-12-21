package feature_test

import (
	"strings"
	"testing"
)

func TestMCPManagesSavedQueries(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.service}

	if got := m.ok("list_saved_queries", nil).([]any); len(got) != 0 {
		t.Fatalf("want no saved queries, got %v", got)
	}
	saved := m.ok("create_saved_query", map[string]any{"name": "Count users", "sql": "select count(*) from _tp_users"}).(map[string]any)
	id := saved["id"].(float64)
	if saved["name"] != "Count users" {
		t.Fatalf("saved %v", saved)
	}
	updated := m.ok("update_saved_query", map[string]any{"id": id, "name": "Users"}).(map[string]any)
	if updated["name"] != "Users" || updated["sql"] != "select count(*) from _tp_users" {
		t.Fatalf("updated %v", updated)
	}
	if list := m.ok("list_saved_queries", nil).([]any); len(list) != 1 || list[0].(map[string]any)["name"] != "Users" {
		t.Fatalf("list %v", list)
	}

	if text, failed := m.call("create_saved_query", map[string]any{"name": " ", "sql": "select 1"}); !failed || !strings.Contains(text, "needs a name") {
		t.Fatalf("a blank name should fail clearly: %s", text)
	}
	if text, failed := m.call("update_saved_query", map[string]any{"id": 999, "sql": "select 2"}); !failed || !strings.Contains(text, "list_saved_queries") {
		t.Fatalf("a missing query should point at list_saved_queries: %s", text)
	}
	m.ok("delete_saved_query", map[string]any{"id": id})
	if list := m.ok("list_saved_queries", nil).([]any); len(list) != 0 {
		t.Fatalf("list after delete %v", list)
	}

	anon := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.anon}
	if text, failed := anon.call("list_saved_queries", nil); !failed || !strings.Contains(text, "sql scope") {
		t.Fatalf("the anon key should lack the sql scope: %s", text)
	}
}

func TestMCPBacksUpAndRestores(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.service}

	annotations := map[string]map[string]any{}
	for _, raw := range m.rpc("tools/list", nil)["tools"].([]any) {
		tool := raw.(map[string]any)
		annotations[tool["name"].(string)] = tool["annotations"].(map[string]any)
	}
	if annotations["restore_backup"]["destructiveHint"] != true || annotations["delete_backup"]["destructiveHint"] != true ||
		annotations["list_backups"]["readOnlyHint"] != true || annotations["create_backup"]["destructiveHint"] != false {
		t.Fatalf("backup tool annotations: %v", annotations)
	}

	m.ok("execute_sql", map[string]any{"query": "create table notes (id integer primary key, body text); insert into notes (body) values ('before')"})
	backup := m.ok("create_backup", nil).(map[string]any)
	if backup["kind"] != "manual" || !strings.HasSuffix(backup["download_url"].(string), "/backups/"+backup["id"].(string)+"/download") {
		t.Fatalf("backup %v", backup)
	}
	m.ok("execute_sql", map[string]any{"query": "insert into notes (body) values ('after')"})

	list := m.ok("list_backups", nil).(map[string]any)
	if len(list["backups"].([]any)) != 1 || list["automatic"].(map[string]any)["enabled"] != false {
		t.Fatalf("list_backups %v", list)
	}

	restored := m.ok("restore_backup", map[string]any{"id": backup["id"]}).(map[string]any)
	if restored["safety_backup"].(map[string]any)["kind"] != "pre_restore" {
		t.Fatalf("restore %v", restored)
	}
	rows := m.ok("execute_sql", map[string]any{"query": "select count(*) from notes"}).(map[string]any)["results"].([]any)[0].(map[string]any)["rows"].([]any)
	if rows[0].([]any)[0] != float64(1) {
		t.Fatalf("restored rows %v", rows)
	}

	if text, failed := m.call("restore_backup", map[string]any{"id": "nope"}); !failed || !strings.Contains(text, "does not exist") {
		t.Fatalf("restoring a missing backup should fail clearly: %s", text)
	}
	m.ok("delete_backup", map[string]any{"id": backup["id"]})
}
