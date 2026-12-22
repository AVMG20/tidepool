package feature_test

import (
	"encoding/json"
	"fmt"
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
	}}).(map[string]any)
	if len(inserted["rows"].([]any)) != 2 || inserted["count"] != float64(2) {
		t.Fatalf("want 2 rows, got %v", inserted)
	}
	selected := m.ok("select_rows", map[string]any{"table": "todos", "columns": []string{"title"}, "filters": []map[string]any{{"column": "done", "op": "is", "value": "false"}}, "count": true}).(map[string]any)
	if selected["total"] != float64(1) || selected["rows"].([]any)[0].(map[string]any)["title"] != "Ship it" {
		t.Fatalf("unexpected select %v", selected)
	}
	near := m.ok("vector_search", map[string]any{"table": "todos", "column": "embedding", "vector": []float64{0.1, 0.9}, "k": 1}).(map[string]any)["rows"].([]any)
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
	fn := m.ok("create_function", map[string]any{"slug": "todo-rules", "skip_tests": true, "http": false, "hooks": []map[string]string{{"table": "todos", "event": "before_insert"}}, "source": rules}).(map[string]any)
	if fn["build_error"] != nil || fn["version"] != float64(1) {
		t.Fatalf("unexpected function %v", fn)
	}
	if text, failed := m.call("update_function", map[string]any{"slug": "todo-rules", "skip_tests": true, "source": "package main\nfunc Hook( {"}); !failed || !strings.Contains(text, "does not build") {
		t.Fatalf("a broken update should report its build error, got %s", text)
	}
	fixed := m.ok("update_function", map[string]any{"slug": "todo-rules", "skip_tests": true, "source": rules}).(map[string]any)
	if fixed["version"] != float64(3) || m.ok("get_function", map[string]any{"slug": "todo-rules"}).(map[string]any)["source"] != rules {
		t.Fatalf("unexpected fixed function %v", fixed)
	}

	text, failed := m.call("insert_rows", map[string]any{"table": "todos", "rows": []map[string]any{{"title": "   "}}})
	if !failed || !strings.Contains(text, "a todo needs a title") {
		t.Fatalf("the hook should reject the row, got %s", text)
	}
	trimmed := m.ok("insert_rows", map[string]any{"table": "todos", "rows": []map[string]any{{"title": "  Plan  "}}}).(map[string]any)["rows"].([]any)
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
	if tables := account.ok("list_tables", map[string]any{"project": ref}).([]any); len(tables) != 2 {
		t.Fatalf("want the new table, got %v", tables)
	}
	if text, failed := account.call("drop_column", map[string]any{"project": ref, "table": "users", "column": "email"}); !failed || !strings.Contains(text, "kept in sync by Tidepool Auth") {
		t.Fatalf("system columns of users are locked, got %s", text)
	}
	if text, failed := account.call("delete_rows", map[string]any{"project": ref, "table": "users", "filters": []map[string]any{{"column": "email", "op": "eq", "value": "x@example.com"}}}); !failed || !strings.Contains(text, "deleted with their end user") {
		t.Fatalf("users rows are deleted with their user, got %s", text)
	}
	account.ok("add_column", map[string]any{"project": ref, "table": "users", "column": map[string]any{"name": "nickname", "type": "text"}})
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

func TestMCPTellsAnAgentHowToFixItsCalls(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.service}

	m.ok("create_table", map[string]any{"name": "products", "columns": []map[string]any{
		{"name": "name", "type": "text", "rules": []string{"required", "max:20"}},
		{"name": "price", "type": "real", "default": 0, "rules": []string{"numeric", "min:0"}},
		{"name": "stock", "type": "integer", "default": 0},
	}})
	m.ok("create_table", map[string]any{"project": f.project.Ref, "name": "orders", "timestamps": true, "columns": []map[string]any{
		{"name": "product_id", "type": "integer", "not_null": true, "references": map[string]any{"table": "products"}},
		{"name": "quantity", "type": "integer", "rules": []string{"required", "min:1"}},
		{"name": "total", "type": "real", "read_only": true},
	}})
	if tools := m.rpc("tools/list", nil)["tools"].([]any); tools[0].(map[string]any)["annotations"] == nil {
		t.Fatal("tools should carry annotations")
	}

	checks := []struct {
		tool string
		args map[string]any
		want []string
	}{
		{"select_rows", map[string]any{"table": "products", "where": map[string]any{"id": 1}}, []string{`does not take the argument "where"`, "filters"}},
		{"select_rows", map[string]any{"project": "someotherref", "table": "products"}, []string{"works on project " + f.project.Ref}},
		{"select_rows", map[string]any{"table": "products", "limit": "5"}, []string{"limit must be an integer, not a string"}},
		{"select_rows", map[string]any{"table": "product"}, []string{`did you mean "products"?`}},
		{"select_rows", map[string]any{"table": "products", "filters": []map[string]any{{"column": "nme", "op": "eq", "value": "x"}}}, []string{`did you mean "name"?`}},
		{"create_table", map[string]any{"name": "x", "columns": []map[string]any{{"name": "a", "type": "vector", "dimensions": "3"}}}, []string{"dimensions must be an integer, not a string"}},
		{"insert_rows", map[string]any{"table": "products", "rows": []map[string]any{{"name": "Mug"}, {"price": -1}}}, []string{"validation_failed", `"price":["The price field must be at least 0."]`, `"name":["The name field is required."]`, "row: 1"}},
		{"insert_rows", map[string]any{"table": "orders", "rows": []map[string]any{{"product_id": 42, "quantity": 1}}}, []string{"FOREIGN KEY", "a referenced row doesn't exist"}},
		{"drop_table", map[string]any{"table": "products"}, []string{"referenced by orders.product_id"}},
		{"add_column", map[string]any{"table": "products", "column": map[string]any{"name": "sku", "type": "text", "not_null": true, "unique": true}}, nil},
	}
	m.ok("insert_rows", map[string]any{"table": "products", "rows": []map[string]any{{"name": "Mug", "price": 5, "stock": 1}}})
	checks[len(checks)-1].want = []string{"give the column a default"}
	for _, c := range checks {
		text, failed := m.call(c.tool, c.args)
		if !failed {
			t.Errorf("%s %v should fail, got %s", c.tool, c.args, text)
		}
		for _, want := range c.want {
			if !strings.Contains(text, want) {
				t.Errorf("%s %v: want %q in %s", c.tool, c.args, want, text)
			}
		}
	}
	if table := m.ok("describe_table", map[string]any{"table": "products"}).(map[string]any); table["indexes"] == nil {
		t.Errorf("indexes should be a list, got %v", table["indexes"])
	}

	// A hook-only function needs no http flag, and hooks on missing tables
	// are pointed out.
	source := `package main

import "tidepool"

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	if w.Phase == "after" {
		n, err := ctx.DB.Exec("UPDATE products SET stock = stock - ? WHERE id = ? AND stock >= ?", w.New["quantity"], w.New["product_id"], w.New["quantity"])
		if err != nil {
			return err
		}
		if n == 0 {
			return tidepool.Reject(409, "out of stock")
		}
		return nil
	}
	if ctx.User.Role == "anon" {
		return tidepool.Reject(401, "sign in to order")
	}
	return nil
}
`
	fn := m.ok("create_function", map[string]any{"slug": "orders", "skip_tests": true, "source": source, "hooks": []map[string]string{
		{"table": "orders", "event": "before_insert"}, {"table": "orders", "event": "after_insert"}, {"table": "order_lines", "event": "before_insert"},
	}}).(map[string]any)
	if fn["http"] != false || fn["build_error"] != nil || !strings.Contains(fmt.Sprint(fn["warnings"]), "no table order_lines") {
		t.Fatalf("unexpected function %v", fn)
	}
	m.ok("insert_rows", map[string]any{"table": "orders", "rows": []map[string]any{{"product_id": 1, "quantity": 1}}})
	text, _ := m.call("insert_rows", map[string]any{"table": "orders", "rows": []map[string]any{{"product_id": 1, "quantity": 1}}})
	if !strings.Contains(text, "out of stock (rejected with status 409 by the after_insert hook of function orders") {
		t.Fatalf("a rejection should name its hook, got %s", text)
	}
	test := m.ok("invoke_function", map[string]any{"slug": "orders", "event": "before_insert", "new": map[string]any{"product_id": 1, "quantity": 1}, "user": map[string]any{"role": "anon"}}).(map[string]any)
	if test["accepted"] != false || test["status"] != float64(401) {
		t.Fatalf("the hook should run as an anon client, got %v", test)
	}

	// An agent can sign in as an end user to test the REST API as them.
	m.ok("create_user", map[string]any{"email": "ada@example.com", "password": "secret123"})
	session := m.ok("issue_user_token", map[string]any{"email": "ada@example.com"}).(map[string]any)
	jwt := session["access_token"].(string)
	client.WithToken(jwt).PostJSON("/rest/v1/"+f.project.Ref+"/orders", map[string]any{"product_id": 1, "quantity": 1, "total": 1}).
		AssertStatus(400).AssertJSONPath("error.code", "read_only_column")

	llms := m.ok("get_llms_txt", nil).(string)
	if !strings.Contains(llms, f.anon) || strings.Index(llms, "`orders` before_insert") > strings.Index(llms, "`orders` after_insert") {
		t.Fatalf("llms.txt should show the anon key and list hooks in run order:\n%s", llms)
	}

}

func TestMCPScopeErrorsSayWhatToDo(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	_, secret, err := projects.CreateToken(client.Context(), &f.project, projects.NewToken{Name: "reader", Role: "service", Scopes: []string{"data:read"}})
	if err != nil {
		t.Fatal(err)
	}
	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: secret}
	instructions := m.rpc("initialize", map[string]any{"protocolVersion": "2025-06-18"})["instructions"].(string)
	if !strings.Contains(instructions, "scopes data:read") {
		t.Errorf("the instructions should name the key's scopes: %s", instructions)
	}
	if text, _ := m.call("insert_rows", map[string]any{"table": "x", "rows": []any{}}); !strings.Contains(text, "lacks the data:write scope (it has data:read)") {
		t.Errorf("unexpected scope error %s", text)
	}
	if text, _ := m.call("rename_project", map[string]any{"name": "x"}); !strings.Contains(text, "account token") || strings.Contains(text, "managing keys") {
		t.Errorf("unexpected manage error %s", text)
	}
}

func TestMCPManagesJobsAndSchedules(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.service}

	fn := m.ok("create_function", map[string]any{"slug": "mailer", "skip_tests": true, "http": false, "source": mailerJob, "schedules": []string{"0 9 * * *"}}).(map[string]any)
	if fn["schedules"].([]any)[0] != "0 9 * * *" || !strings.Contains(fn["next_run"].(string), "T09:00:00") {
		t.Fatalf("the summary should hold the schedules and next run, got %v", fn)
	}
	if text, failed := m.call("update_function", map[string]any{"slug": "mailer", "schedules": []string{"every day"}}); !failed || !strings.Contains(text, "every day") {
		t.Fatalf("a bad schedule should be refused, got %s", text)
	}
	if text, failed := m.call("update_function", map[string]any{"slug": "mailer", "skip_tests": true, "source": "package main\n\nimport \"tidepool\"\n\nfunc Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) { return nil, nil }\n"}); !failed || !strings.Contains(text, "Job") {
		t.Fatalf("schedules without func Job should not build, got %s", text)
	}
	m.ok("update_function", map[string]any{"slug": "mailer", "skip_tests": true, "source": mailerJob})

	if schedules := m.ok("list_schedules", nil).([]any); len(schedules) != 1 || schedules[0].(map[string]any)["function"] != "mailer" {
		t.Fatalf("unexpected schedules %v", schedules)
	}

	test := m.ok("invoke_function", map[string]any{"slug": "mailer", "job": map[string]any{"to": "ada@example.com"}}).(map[string]any)
	if test["ok"] != true || test["logs"].([]any)[0] != "mailing ada@example.com" {
		t.Fatalf("unexpected job test %v", test)
	}

	job := m.ok("queue_job", map[string]any{"slug": "mailer", "payload": map[string]any{"to": "ada@example.com"}, "delay_seconds": 60}).(map[string]any)
	if job["status"] != "pending" {
		t.Fatalf("unexpected job %v", job)
	}
	if jobs := m.ok("list_jobs", map[string]any{"slug": "mailer", "status": "pending"}).([]any); len(jobs) != 1 || jobs[0].(map[string]any)["function"] != "mailer" {
		t.Fatalf("unexpected jobs %v", jobs)
	}
	if text, failed := m.call("retry_job", map[string]any{"id": job["id"]}); !failed || !strings.Contains(text, "only failed jobs") {
		t.Fatalf("only failed jobs can be retried, got %s", text)
	}
	m.ok("delete_job", map[string]any{"id": job["id"]})
	if jobs := m.ok("list_jobs", nil).([]any); len(jobs) != 0 {
		t.Fatalf("the job should be gone, got %v", jobs)
	}
	if text, failed := m.call("delete_job", map[string]any{"id": job["id"]}); !failed || !strings.Contains(text, "does not exist") {
		t.Fatalf("deleting a missing job should fail, got %s", text)
	}
}
