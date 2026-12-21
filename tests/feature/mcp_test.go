package feature_test

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"app/projects"
)

type mcpClient struct {
	t      *testing.T
	client *laraveltest.Client
	path   string
	token  string
	next   int
}

func (m *mcpClient) rpc(method string, params any) map[string]any {
	m.t.Helper()
	m.next++
	res := m.client.WithToken(m.token).PostJSON(m.path, map[string]any{"jsonrpc": "2.0", "id": m.next, "method": method, "params": params}).
		AssertOK().AssertHeader("Content-Type", "application/json")
	out := res.JSON[map[string]any]()
	if out["error"] != nil {
		m.t.Fatalf("%s failed: %v", method, out["error"])
	}
	return out["result"].(map[string]any)
}

// call runs a tool and returns its text and whether it failed.
func (m *mcpClient) call(name string, args map[string]any) (string, bool) {
	m.t.Helper()
	res := m.rpc("tools/call", map[string]any{"name": name, "arguments": args})
	text := res["content"].([]any)[0].(map[string]any)["text"].(string)
	return text, res["isError"] == true
}

// ok runs a tool that must succeed and decodes its JSON result.
func (m *mcpClient) ok(name string, args map[string]any) any {
	m.t.Helper()
	text, failed := m.call(name, args)
	if failed {
		m.t.Fatalf("%s: %s", name, text)
	}
	var v any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		return text
	}
	return v
}

func TestMCPToolsAreWellFormed(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	_, pat, err := projects.CreateAccountToken(client.Context(), &f.user, projects.NewToken{Name: "agent"})
	if err != nil {
		t.Fatal(err)
	}
	project := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.service}
	account := &mcpClient{t: t, client: client, path: "/mcp", token: pat}

	init := project.rpc("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "1"}})
	if init["protocolVersion"] != "2025-06-18" || !strings.Contains(init["instructions"].(string), "no row-level security") {
		t.Fatalf("unexpected initialize result %v", init)
	}
	client.WithToken(f.service).PostJSON(project.path, map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}).AssertAccepted()
	client.WithToken(f.service).Get(project.path).AssertMethodNotAllowed()
	project.rpc("ping", nil)

	name := regexp.MustCompile(`^[a-z]+(_[a-z]+)*$`)
	projectTools := project.rpc("tools/list", nil)["tools"].([]any)
	accountTools := account.rpc("tools/list", nil)["tools"].([]any)
	if len(projectTools) < 45 || len(accountTools) != len(projectTools)+3 {
		t.Fatalf("got %d project tools and %d account tools", len(projectTools), len(accountTools))
	}

	seen := map[string]bool{}
	for _, raw := range accountTools {
		tool := raw.(map[string]any)
		n := tool["name"].(string)
		if !name.MatchString(n) || seen[n] {
			t.Errorf("tool name %q must be unique snake_case", n)
		}
		seen[n] = true
		if d, _ := tool["description"].(string); len(d) < 20 {
			t.Errorf("tool %s needs a description", n)
		}
		schema := tool["inputSchema"].(map[string]any)
		props, ok := schema["properties"].(map[string]any)
		if schema["type"] != "object" || !ok || schema["additionalProperties"] != false {
			t.Errorf("tool %s has a malformed schema: %v", n, schema)
		}
		for p, def := range props {
			d := def.(map[string]any)
			if d["type"] == nil && d["description"] == nil {
				t.Errorf("tool %s parameter %s needs a type or description", n, p)
			}
		}
		required, _ := schema["required"].([]any)
		for _, r := range required {
			if props[r.(string)] == nil {
				t.Errorf("tool %s requires unknown parameter %v", n, r)
			}
		}
		if n == "list_tables" && (len(required) != 1 || required[0] != "project") {
			t.Errorf("account tools need a project argument, got %v", required)
		}
	}
	for _, n := range []string{"list_projects", "create_project", "delete_project", "list_tables", "create_table", "select_rows", "vector_search", "execute_sql", "create_function", "list_hooks", "invoke_function", "set_secret", "create_webhook", "create_token", "create_user", "upload_object", "get_openapi", "get_llms_txt"} {
		if !seen[n] {
			t.Errorf("missing tool %s", n)
		}
	}

	resources := project.rpc("resources/list", nil)["resources"].([]any)
	if len(resources) != 4 {
		t.Fatalf("want 4 resources, got %v", resources)
	}
	sdk := project.rpc("resources/read", map[string]any{"uri": "tidepool://sdk"})["contents"].([]any)[0].(map[string]any)
	if !strings.HasPrefix(sdk["text"].(string), "# Tidepool functions SDK") {
		t.Fatal("the sdk resource should hold the reference")
	}
}

func TestMCPBuildsABackendEndToEnd(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.service}

	m.ok("create_table", map[string]any{"name": "todos", "timestamps": true, "columns": []map[string]any{
		{"name": "title", "type": "text", "not_null": true},
		{"name": "done", "type": "boolean", "default": "false"},
		{"name": "embedding", "type": "vector", "dimensions": 2},
	}})
	if text, failed := m.call("create_table", map[string]any{"name": "bad", "columns": []map[string]any{{"name": "x", "type": "nope"}}}); !failed || !strings.Contains(text, "unknown column type") {
		t.Fatalf("bad column types should fail helpfully, got %s", text)
	}

	inserted := m.ok("insert_rows", map[string]any{"table": "todos", "rows": []map[string]any{
		{"title": "Ship it", "embedding": []float64{1, 0}},
		{"title": "Write docs", "done": true, "embedding": []float64{0, 1}},
	}}).([]any)
	if len(inserted) != 2 {
		t.Fatalf("want 2 rows, got %v", inserted)
	}
	selected := m.ok("select_rows", map[string]any{"table": "todos", "columns": []string{"title"}, "filters": []map[string]any{{"column": "done", "op": "is", "value": "false"}}, "count": true}).(map[string]any)
	if selected["total"] != float64(1) || selected["rows"].([]any)[0].(map[string]any)["title"] != "Ship it" {
		t.Fatalf("unexpected select %v", selected)
	}
	near := m.ok("vector_search", map[string]any{"table": "todos", "column": "embedding", "vector": []float64{0.1, 0.9}, "k": 1}).([]any)
	if near[0].(map[string]any)["title"] != "Write docs" {
		t.Fatalf("unexpected nearest %v", near)
	}

	m.ok("get_sdk_reference", nil)
	rules := `package main

import (
	"strings"

	"tidepool"
)

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	title, _ := w.New["title"].(string)
	if strings.TrimSpace(title) == "" {
		return tidepool.Reject(422, "a todo needs a title")
	}
	w.New["title"] = strings.TrimSpace(title)
	return nil
}
`
	fn := m.ok("create_function", map[string]any{"slug": "todo-rules", "http": false, "hooks": []map[string]string{{"table": "todos", "event": "before_insert"}}, "source": rules}).(map[string]any)
	if fn["build_error"] != nil || fn["version"] != float64(1) {
		t.Fatalf("unexpected function %v", fn)
	}
	if text, failed := m.call("update_function", map[string]any{"slug": "todo-rules", "source": "package main\nfunc Hook( {"}); !failed || !strings.Contains(text, "does not build") {
		t.Fatalf("a broken update should report its build error, got %s", text)
	}
	fixed := m.ok("update_function", map[string]any{"slug": "todo-rules", "source": rules}).(map[string]any)
	if fixed["version"] != float64(3) || m.ok("get_function", map[string]any{"slug": "todo-rules"}).(map[string]any)["source"] != rules {
		t.Fatalf("unexpected fixed function %v", fixed)
	}

	text, failed := m.call("insert_rows", map[string]any{"table": "todos", "rows": []map[string]any{{"title": "   "}}})
	if !failed || !strings.Contains(text, "a todo needs a title") {
		t.Fatalf("the hook should reject the row, got %s", text)
	}
	trimmed := m.ok("insert_rows", map[string]any{"table": "todos", "rows": []map[string]any{{"title": "  Plan  "}}}).([]any)
	if trimmed[0].(map[string]any)["title"] != "Plan" {
		t.Fatalf("the hook should trim the title, got %v", trimmed)
	}

	test := m.ok("invoke_function", map[string]any{"slug": "todo-rules", "event": "before_insert", "new": map[string]any{"title": ""}}).(map[string]any)
	if test["accepted"] != false || test["error"] != "a todo needs a title" {
		t.Fatalf("unexpected hook test %v", test)
	}
	if logs := m.ok("get_function_logs", map[string]any{"slug": "todo-rules"}).([]any); len(logs) < 3 {
		t.Fatalf("want the invocations logged, got %v", logs)
	}

	results := m.ok("execute_sql", map[string]any{"query": "SELECT count(*) AS n FROM todos"}).(map[string]any)["results"].([]any)
	if results[0].(map[string]any)["rows"].([]any)[0].([]any)[0] != float64(3) {
		t.Fatalf("unexpected sql result %v", results)
	}
	if text, failed := m.call("execute_sql", map[string]any{"query": "SELECT * FROM nope"}); !failed || !strings.Contains(text, "statement 1 failed") {
		t.Fatalf("sql errors should name the statement, got %s", text)
	}

	m.ok("set_secret", map[string]any{"name": "API_KEY", "value": "s3cret"})
	if secrets := m.ok("list_secrets", nil).([]any); len(secrets) != 1 || secrets[0].(map[string]any)["value"] != nil {
		t.Fatalf("secrets should list names only, got %v", secrets)
	}
	webhook := m.ok("create_webhook", map[string]any{"url": "https://example.com/hook", "table": "todos", "events": []string{"INSERT"}}).(map[string]any)
	if webhook["secret"] == nil {
		t.Fatal("a new webhook returns its secret")
	}
	m.ok("create_bucket", map[string]any{"name": "docs", "public": true})
	upload := m.ok("upload_object", map[string]any{"bucket": "docs", "path": "notes/hello.txt", "content": "Hello"}).(map[string]any)
	if !strings.HasSuffix(upload["urls"].(map[string]any)["url"].(string), "/storage/v1/"+f.project.Ref+"/object/docs/notes/hello.txt") {
		t.Fatalf("unexpected upload %v", upload)
	}
	if read := m.ok("read_object", map[string]any{"bucket": "docs", "path": "notes/hello.txt"}).(map[string]any); read["content"] != "Hello" {
		t.Fatalf("unexpected read %v", read)
	}

	if llms := m.ok("get_llms_txt", nil).(string); !strings.Contains(llms, "### todos") || !strings.Contains(llms, "todo-rules") {
		t.Fatal("llms.txt should describe the table and the function")
	}
	doc := m.ok("get_openapi", nil).(map[string]any)
	if doc["paths"].(map[string]any)["/rest/v1/"+f.project.Ref+"/todos"] == nil {
		t.Fatal("the OpenAPI document should have the todos path")
	}
}

func TestMCPChecksTokensAndScopes(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	_, pat, err := projects.CreateAccountToken(client.Context(), &f.user, projects.NewToken{Name: "agent"})
	if err != nil {
		t.Fatal(err)
	}

	client.PostJSON("/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}).AssertUnauthorized()
	client.WithToken(f.service).PostJSON("/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}).AssertUnauthorized()

	anon := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.anon}
	if text, failed := anon.call("create_table", map[string]any{"name": "x", "columns": []any{}}); !failed || !strings.Contains(text, "schema:write") {
		t.Fatalf("anon keys cannot change the schema, got %s", text)
	}
	if text, failed := anon.call("list_tokens", nil); !failed || !strings.Contains(text, "account token") {
		t.Fatalf("project keys cannot manage keys, got %s", text)
	}

	account := &mcpClient{t: t, client: client, path: "/mcp", token: pat}
	created := account.ok("create_project", map[string]any{"name": "Agent made"}).(map[string]any)
	ref := created["project"].(map[string]any)["ref"].(string)
	if created["service_key"] == nil {
		t.Fatal("create_project returns the service key")
	}
	if list := account.ok("list_projects", nil).([]any); len(list) != 2 {
		t.Fatalf("want 2 projects, got %v", list)
	}
	account.ok("create_table", map[string]any{"project": ref, "name": "notes", "columns": []map[string]any{{"name": "body", "type": "text"}}})
	if tables := account.ok("list_tables", map[string]any{"project": ref}).([]any); len(tables) != 1 {
		t.Fatalf("want the new table, got %v", tables)
	}
	if text, failed := account.call("list_tables", map[string]any{"project": "nosuchproject"}); !failed || !strings.Contains(text, "list_projects") {
		t.Fatalf("unknown projects should point at list_projects, got %s", text)
	}
	if text, failed := account.call("list_tables", nil); !failed || !strings.Contains(text, `"project"`) {
		t.Fatalf("a missing project argument should be explained, got %s", text)
	}
	account.ok("delete_project", map[string]any{"project": ref})

	res := client.WithToken(pat).PostJSON("/mcp", map[string]any{"jsonrpc": "2.0", "id": 9, "method": "tools/call", "params": map[string]any{"name": "nope"}}).AssertOK().JSON[map[string]any]()
	if res["error"].(map[string]any)["code"] != float64(-32602) {
		t.Fatalf("unknown tools are a protocol error, got %v", res)
	}
}
