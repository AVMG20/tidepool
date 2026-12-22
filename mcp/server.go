// Package mcp is Tidepool's Model Context Protocol server: JSON-RPC 2.0 over
// Streamable HTTP (plain JSON responses), with tools for everything the
// dashboard can do. /mcp/{ref} works on one project; /mcp takes an account
// token and adds project management, with a project argument on every tool.
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/web"

	"app/access"
	"app/models"
	"app/projects"
	"app/tursodb"
)

const serverVersion = "0.1.0"

var protocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

const (
	codeParse          = -32700
	codeInvalidRequest = -32600
	codeNoMethod       = -32601
	codeInvalidParams  = -32602
)

// Serve answers MCP requests. The route runs access.Project{} for
// /mcp/{ref} and access.Account{} for /mcp.
func Serve(r *web.Request) *web.Response {
	if r.Method != http.MethodPost {
		return access.Deny(http.StatusMethodNotAllowed, "this MCP server answers POST requests with JSON (no SSE stream)").WithHeader("Allow", "POST")
	}

	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return reply(response{Error: &rpcError{Code: codeParse, Message: "could not read the request body"}})
	}
	var req request
	if err := json.Unmarshal(raw, &req); err != nil {
		return reply(response{Error: &rpcError{Code: codeParse, Message: "invalid JSON-RPC message: " + err.Error()}})
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		return reply(response{ID: req.ID, Error: &rpcError{Code: codeInvalidRequest, Message: `a request needs "jsonrpc": "2.0" and a method`}})
	}
	if len(req.ID) == 0 || string(req.ID) == "null" {
		return web.NoContent().WithStatus(http.StatusAccepted)
	}

	s := session{ctx: r, principal: access.From(r)}
	result, rpcErr := s.dispatch(req)
	return reply(response{ID: req.ID, Result: result, Error: rpcErr})
}

func reply(res response) *web.Response {
	res.JSONRPC = "2.0"
	if res.ID == nil {
		res.ID = json.RawMessage("null")
	}
	body, err := json.Marshal(res)
	if err != nil {
		body, _ = json.Marshal(response{JSONRPC: "2.0", ID: res.ID, Error: &rpcError{Code: -32603, Message: err.Error()}})
	}
	return web.Text(string(body)).WithHeader("Content-Type", "application/json")
}

// session is one request's view: a project (for /mcp/{ref}) or an account.
type session struct {
	ctx       context.Context
	principal *access.Principal
}

func (s session) account() bool { return s.principal.Project == nil }

func (s session) dispatch(req request) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		version := protocolVersions[0]
		if slices.Contains(protocolVersions, p.ProtocolVersion) {
			version = p.ProtocolVersion
		}
		return map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}, "resources": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "tidepool", "title": "Tidepool", "version": serverVersion},
			"instructions":    s.instructions(),
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": s.list()}, nil
	case "resources/list":
		return map[string]any{"resources": s.resources()}, nil
	case "resources/templates/list":
		return map[string]any{"resourceTemplates": []any{}}, nil
	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, &rpcError{Code: codeInvalidParams, Message: "invalid resources/read params: " + err.Error()}
		}
		contents, err := s.read(p.URI)
		if err != nil {
			return nil, &rpcError{Code: codeInvalidParams, Message: err.Error()}
		}
		return map[string]any{"contents": []any{contents}}, nil
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, &rpcError{Code: codeInvalidParams, Message: "invalid tools/call params: " + err.Error()}
		}
		t, ok := s.find(p.Name)
		if !ok {
			return nil, &rpcError{Code: codeInvalidParams, Message: fmt.Sprintf("unknown tool %q: call tools/list to see the tools", p.Name)}
		}
		return s.call(t, p.Arguments), nil
	}
	return nil, &rpcError{Code: codeNoMethod, Message: "method not found: " + req.Method}
}

func (s session) instructions() string {
	text := `Tidepool is a backend-as-a-service on Turso (SQLite with vectors). Each project has its own database with an auto-generated REST API, end-user auth (email/password, hour-long JWTs with refresh tokens), file storage with image transforms, realtime over WebSocket, webhooks, and Go functions.

There is no row-level security. Keys grant coarse scopes (an anon key can read, a service key can do anything) and business rules live in code: Go functions served over HTTP at /functions/v1/{ref}/{slug}, or attached to table writes as hooks in three phases:
- before_insert/update/delete: in the write's transaction, before the row is written. Validate, reject with tidepool.Reject (nothing is written), or change w.New (e.g. fill read-only columns like prices and totals).
- after_insert/update/delete: in the same transaction, after the row is written (w.New has its id). Write to other tables with ctx.DB (stock, audit rows): it all commits or rolls back together, and tidepool.Reject rolls back everything.
- on_insert/update/delete: after commit, asynchronously, for side effects outside the database (emails, ctx.Fetch). Cannot reject.
Writes a hook makes run that table's hooks too, up to 8 levels deep.

Slow or retryable work (emails, embeddings, third-party APIs) goes in a function's func Job(ctx, job): queue it with ctx.Queue("slug", payload) from any function (from a hook it is only queued if the write commits), or give the function schedules (5-field cron in UTC, e.g. "*/15 * * * *"). Jobs run in the background with up to 3 attempts; list_jobs shows pending and failed ones.

Hooks only run on writes, so scope reads explicitly, or every client can read every row (REST and realtime):
- Zero code: mark the column that holds the end user's id as the table's owner (set_column_access owner: true, or owner in create_table/add_column; text or uuid). Client inserts fill it with the signed-in user's id, clients can't change it, and they only read, update, delete and get realtime changes of their own rows. The anon key sees nothing and can't write.
- Code: a before_select hook runs for every client read (REST select, count and nearest, the rows a client update/delete may touch, and realtime subscriptions). It adds column conditions with w.Where("user_id", ctx.User.ID), w.Filter("level", "lte", 3) and w.Or(tidepool.Eq("public", true), tidepool.Eq("user_id", ctx.User.ID)), all ANDed with the client's own filters, or denies the read with tidepool.Reject. It never runs for the service role, MCP, the dashboard or functions. Both stack (AND).

End users have a row in the users table (same id as the auth user). Add profile columns to it like any table (add_column, rules, hidden, read_only, references to users.id from other tables); sign-up data, getUser and updateUser in the JS SDK use them. Its system columns (id, email, created_at, last_sign_in_at, email_confirmed_at) are kept in sync by auth: nobody can set, rename, retype or drop them, and the table can't be renamed or dropped. id is the owner column, so end users read and update only their own row. Rows come and go with the users: create_user and delete_user (or sign-up), never insert_rows/delete_rows.

Columns carry access flags for clients (the anon key and signed-in end users): use read_only plus a before_insert hook for server-computed fields (slugs, scores), hidden for internal fields clients must never see, and owner for the column that says whose row it is. Set them with set_column_access, or hidden/read_only/owner in create_table, add_column and alter_column.

For plain validation, give columns Laravel-style rules instead of writing a hook: ["required","string","max:120"], ["nullable","numeric","min:0"], ["email","unique"], ["exists:users,id"]. They run on every insert and update after the before hooks (so hooks can fill values first) and answer 422 validation_failed with per-field messages. Set them with set_column_rules, or rules in create_table, add_column and alter_column.

Typical workflow:
1. get_project and list_tables to see what exists; list_hooks to see which tables have which hooks.
2. create_table / add_column to shape the schema (types: text, integer, real, numeric, boolean, json, datetime, date, uuid, blob, vector with dimensions; read_only columns can only be set by hooks). timestamps: true adds created_at and updated_at, kept up to date for you. references adds an enforced foreign key (on_delete cascade, set null or restrict).
3. get_sdk_reference, then create_function with source, tests and hooks, e.g. [{"table":"orders","event":"before_insert"},{"table":"orders","event":"after_insert"}].
   The tests run first, each on an empty copy of the database; when one fails nothing is deployed and you get the failures. New source always needs tests: cover the rules, who may do what, and the failure paths.
4. run_tests after a schema change or when functions work together; invoke_function to try one on real data (an HTTP request, a fake write or a job payload), get_function_logs to debug, update_function to fix. get_project_logs {"level":"error"} shows what failed lately across the project (client API errors, functions, jobs, webhooks).
5. insert_rows / select_rows to check the behaviour end to end; execute_sql for anything else (raw SQL skips hooks and rules).
6. MCP calls with an account token or a service key are trusted (they may set read_only columns and see hidden ones). To check what an app's users get, create_user + issue_user_token and call the REST API (get_llms_txt has the URLs) with that token, or with the anon key from list_tokens.
7. get_llms_txt or get_openapi gives the app developer's view: URLs, keys and example calls.
8. Writing the app's frontend? get_docs {"page":"js-client"} has the JavaScript client (createClient, queries, auth, realtime, storage); get_llms_txt has this project's URL, ref and anon key to plug in.

Tools return JSON: row tools return {"rows": [...]} (writes add "count"). A failed call returns isError with a message that says what to fix; unknown arguments are refused, not ignored.`
	if s.account() {
		text += " This endpoint is account-wide: call list_projects (or create_project) and pass the project's ref as the project argument of every project tool."
	} else {
		text += fmt.Sprintf(" This endpoint works on project %s (no project argument needed).", s.principal.Project.Ref)
		if s.principal.Token != nil && s.principal.Token.Kind == models.TokenProject {
			text += fmt.Sprintf(" This key is a %s key with the scopes %s; tools that need another scope fail with a message naming it.", s.principal.Token.Role, scopeList(s.principal))
		}
	}
	return text
}

func (s session) resources() []map[string]any {
	out := []map[string]any{{"uri": "tidepool://sdk", "name": "sdk", "title": "Functions SDK reference", "description": "How to write Go functions and hooks.", "mimeType": "text/markdown"}}
	if !s.account() {
		out = append(out,
			map[string]any{"uri": "tidepool://schema", "name": "schema", "title": "Database schema", "description": "Every table with its columns and indexes.", "mimeType": "application/json"},
			map[string]any{"uri": "tidepool://llms.txt", "name": "llms.txt", "title": "Project guide", "description": "URLs, keys, tables with example calls, realtime and functions.", "mimeType": "text/markdown"},
			map[string]any{"uri": "tidepool://openapi.json", "name": "openapi.json", "title": "OpenAPI document", "description": "The project's REST, auth, storage and function endpoints.", "mimeType": "application/json"},
		)
	}
	return out
}

func (s session) read(uri string) (map[string]any, error) {
	sources := map[string]string{"tidepool://sdk": "get_sdk_reference", "tidepool://schema": "list_tables", "tidepool://llms.txt": "get_llms_txt", "tidepool://openapi.json": "get_openapi"}
	name, ok := sources[uri]
	if !ok || (s.account() && uri != "tidepool://sdk") {
		return nil, fmt.Errorf("unknown resource %q: see resources/list", uri)
	}
	t, _ := s.find(name)
	res := s.call(t, nil)
	text := res["content"].([]map[string]any)[0]["text"].(string)
	if res["isError"] == true {
		return nil, errors.New(text)
	}
	mime := "application/json"
	if strings.HasSuffix(uri, "sdk") || strings.HasSuffix(uri, ".txt") {
		mime = "text/markdown"
	}
	return map[string]any{"uri": uri, "mimeType": mime, "text": text}, nil
}

func (s session) list() []map[string]any {
	var out []map[string]any
	for _, t := range tools {
		if t.account && !s.account() {
			continue
		}
		props := map[string]any{}
		required := append([]string{}, t.required...)
		for k, v := range t.params {
			props[k] = v
		}
		if s.account() && !t.account {
			props["project"] = map[string]any{"type": "string", "description": "The project ref (see list_projects)."}
			required = append([]string{"project"}, required...)
		}
		schema := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
		if len(required) > 0 {
			schema["required"] = required
		}
		out = append(out, map[string]any{"name": t.name, "description": t.description, "inputSchema": schema, "annotations": annotations(t)})
	}
	return out
}

// annotations are MCP's hints on what a tool does to the project.
func annotations(t tool) map[string]any {
	readOnly := false
	for _, prefix := range []string{"list_", "get_", "describe_", "select_", "read_", "vector_", "run_"} {
		readOnly = readOnly || strings.HasPrefix(t.name, prefix)
	}
	out := map[string]any{"readOnlyHint": readOnly, "openWorldHint": t.name == "test_webhook" || t.name == "invoke_function"}
	if !readOnly {
		destructive := strings.HasPrefix(t.name, "drop_") || strings.HasPrefix(t.name, "delete_") || t.name == "execute_sql" || t.name == "alter_column" || t.name == "rotate_webhook_secret" || t.name == "restore_backup"
		out["destructiveHint"] = destructive
	}
	return out
}

func (s session) find(name string) (tool, bool) {
	for _, t := range tools {
		if t.name == name && (!t.account || s.account()) {
			return t, true
		}
	}
	return tool{}, false
}

func (s session) call(t tool, args map[string]any) map[string]any {
	if args == nil {
		args = map[string]any{}
	}
	if err := s.checkArgs(t, args); err != nil {
		return failure(err)
	}
	c := &call{ctx: s.ctx, principal: s.principal, args: args}

	if !t.account {
		if s.account() {
			ref, err := c.str("project")
			if err != nil {
				return failure(err)
			}
			project, err := projects.Find(s.ctx, s.principal.User, ref)
			if err != nil {
				return failure(fmt.Errorf("project %q not found among your projects (see list_projects)", ref))
			}
			c.principal = &access.Principal{User: s.principal.User, Token: s.principal.Token, Project: &project}
		}
		c.project = c.principal.Project
	}
	if err := allowed(c.principal, t.scope); err != nil {
		return failure(err)
	}

	value, err := t.run(c)
	if err != nil {
		return failure(err)
	}
	return success(value)
}

// checkArgs refuses arguments the tool doesn't take, so a misspelled filter
// can't silently widen a query. On /mcp/{ref} a project argument is allowed
// when it names the endpoint's own project.
func (s session) checkArgs(t tool, args map[string]any) error {
	var unknown []string
	for name, v := range args {
		if _, ok := t.params[name]; ok {
			continue
		}
		if name == "project" && !t.account {
			if s.account() {
				continue
			}
			if ref, _ := v.(string); ref == s.principal.Project.Ref || v == nil {
				delete(args, name)
				continue
			}
			return fmt.Errorf("this endpoint works on project %s only; to use another project, connect to /mcp/<ref> with its key or to /mcp with an account token", s.principal.Project.Ref)
		}
		unknown = append(unknown, name)
	}
	if len(unknown) == 0 {
		return nil
	}
	slices.Sort(unknown)
	valid := slices.Sorted(maps.Keys(t.params))
	if s.account() && !t.account {
		valid = append([]string{"project"}, valid...)
	}
	noun, takes := "argument", "no arguments"
	if len(unknown) > 1 {
		noun = "arguments"
	}
	if len(valid) > 0 {
		takes = strings.Join(valid, ", ")
	}
	return fmt.Errorf("%s does not take the %s %s (it takes %s)", t.name, noun, strings.Join(quoteAll(unknown), ", "), takes)
}

func quoteAll(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = strconv.Quote(n)
	}
	return out
}

func allowed(p *access.Principal, scope string) error {
	switch scope {
	case "":
		return nil
	case scopeManage:
		if !projects.CanManage(p) {
			return errors.New("this tool manages the project or its keys, which needs an account token (tp_pat_...) or the dashboard; project keys can't do it")
		}
		return nil
	}
	if !p.Can(scope) {
		return fmt.Errorf("this key lacks the %s scope (it has %s); use the project's service key, an account token, or a key created with create_token that includes %s", scope, scopeList(p), scope)
	}
	return nil
}

func scopeList(p *access.Principal) string {
	if p.Token == nil || len(p.Token.Scopes.V) == 0 {
		return "no scopes"
	}
	return strings.Join(p.Token.Scopes.V, ", ")
}

// scopeManage marks tools for keys, which only account tokens may manage.
const scopeManage = "manage"

func success(v any) map[string]any {
	text, ok := v.(string)
	if !ok {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return failure(err)
		}
		text = string(b)
	}
	return map[string]any{"content": []map[string]any{{"type": "text", "text": text}}}
}

func failure(err error) map[string]any {
	return map[string]any{"content": []map[string]any{{"type": "text", "text": "Error: " + explain(err)}}, "isError": true}
}

// explain adds what an agent needs to fix a failed call: the fields of a
// validation error, and which hook rejected a write.
func explain(err error) string {
	msg := err.Error()
	var invalid *tursodb.ValidationError
	if errors.As(err, &invalid) {
		fields, _ := json.Marshal(invalid.Fields)
		msg = "validation_failed: " + msg + "\nfields: " + string(fields)
		if invalid.Row >= 0 {
			msg += fmt.Sprintf("\nrow: %d (the index of the failing row; nothing was inserted)", invalid.Row)
		}
		return msg
	}
	if rejected, ok := tursodb.IsRejected(err); ok && rejected.Function != "" {
		status := rejected.Status
		if status == 0 {
			status = 422
		}
		return fmt.Sprintf("%s (rejected with status %d by the %s hook of function %s; nothing was written. get_function_logs shows its logs)", msg, status, rejected.Event, rejected.Function)
	}
	var readOnly *tursodb.ReadOnlyError
	if errors.As(err, &readOnly) {
		return msg + " (this key acts as a client; use the service key or an account token to set it, or fill it in a before hook)"
	}
	if strings.Contains(msg, "FOREIGN KEY constraint failed") {
		return msg + " (a referenced row doesn't exist, or other rows still reference the row you delete; describe_table shows the references)"
	}
	return msg
}
