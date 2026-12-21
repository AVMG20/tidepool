package feature_test

import (
	"strings"
	"testing"
)

func TestEveryWritePathStopsWhenTheStorageQuotaIsUsedUp(t *testing.T) {
	client := platform(t, map[string]string{"TIDEPOOL_DEFAULT_QUOTA_BYTES": "1"})
	f := newProject(t, client)
	todos(t, client, f)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref

	api.PostJSON(base+"/sql", map[string]any{"query": "INSERT INTO todos (title) VALUES ('x')"}).
		AssertStatus(507).AssertJSONPath("error.code", "quota_exceeded")
	api.PostJSON(base+"/sql", map[string]any{"query": "SELECT count(*) FROM todos"}).AssertOK()
	client.WithToken(f.anon).PostJSON("/auth/v1/"+f.project.Ref+"/signup", map[string]any{"email": "a@example.com", "password": "secret123"}).
		AssertStatus(507)

	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.service}
	for name, args := range map[string]map[string]any{
		"insert_rows": {"table": "todos", "rows": []any{map[string]any{"title": "x"}}},
		"update_rows": {"table": "todos", "filters": []any{map[string]any{"column": "id", "op": "eq", "value": 1}}, "values": map[string]any{"title": "y"}},
		"execute_sql": {"query": "INSERT INTO todos (title) VALUES ('x')"},
	} {
		if text, failed := m.call(name, args); !failed || !strings.Contains(text, "quota") {
			t.Errorf("%s: want a quota error, got %s", name, text)
		}
	}
	m.ok("create_bucket", map[string]any{"name": "docs"})
	if text, failed := m.call("upload_object", map[string]any{"bucket": "docs", "path": "a.txt", "content": "hi"}); !failed || !strings.Contains(text, "quota") {
		t.Errorf("upload_object: want a quota error, got %s", text)
	}

	api.PostJSON(base+"/functions", map[string]any{"slug": "writer", "public": true, "source": `package main

import "tidepool"

func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {
	return ctx.DB.Insert("todos", map[string]any{"title": "from a function"})
}
`}).AssertCreated().AssertJSONPath("build_error", nil)
	client.GetJSON("/functions/v1/"+f.project.Ref+"/writer").AssertInternalServerError().
		AssertJSONPathWhere("error.message", func(msg string) bool { return strings.Contains(msg, "quota") })
}
