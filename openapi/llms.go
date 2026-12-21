package openapi

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"go.laravel.com/model"

	"app/functions"
	"app/models"
	"app/realtime"
	"app/tursodb"
)

// LLMs returns llms.txt: a compact Markdown guide to the project for agents.
func LLMs(ctx context.Context, project *models.Project) (string, error) {
	tables, fns, err := load(ctx, project)
	if err != nil {
		return "", err
	}
	base := BaseURL(ctx)
	ref := project.Ref
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }

	w("# %s", project.Name)
	w("")
	w("> Tidepool project `%s`: a Turso (SQLite-compatible) database with a REST API, end-user auth, file storage, realtime and Go functions. There is no row-level security: keys grant coarse scopes and business rules live in functions (hooks).", ref)
	w("")
	w("- Base URL: %s", base)
	w("- REST: %s/rest/v1/%s/{table}", base, ref)
	w("- Auth: %s/auth/v1/%s", base, ref)
	w("- Storage: %s/storage/v1/%s", base, ref)
	w("- Functions: %s/functions/v1/%s/{slug}", base, ref)
	w("- Realtime (WebSocket): %s/realtime/v1/%s?apikey=KEY", WebSocketURL(base), ref)
	w("- OpenAPI: %s/api/v1/projects/%s/openapi.json", base, ref)
	w("- MCP: %s/mcp/%s (project or account token) and %s/mcp (account token, all projects)", base, ref, base)
	w("- Docs for agents: %s/skill.md (start here), %s/llms.txt (every page)", base, base)
	w("")

	w("## Keys")
	w("")
	w("Send `Authorization: Bearer <key>` (or an `apikey` header). The anon key (`tp_anon_...`) is publishable and can read data and use realtime. Service keys (`tp_sk_...`) hold all scopes and must stay on servers. An end user's JWT (from `/auth/v1/%s/token`) can read, write and use realtime; hooks decide what they may do. Scopes: data:read, data:write, schema:write, sql, functions:write, webhooks:write, realtime, auth:admin.", ref)
	w("")
	anonKey := "<anon key>"
	if anon, err := model.Query[models.Token]().WhereEq("project_id", project.ID).WhereEq("role", models.RoleAnon).WhereNotNull("plaintext").OrderBy("id").First(ctx); err == nil && anon.Plaintext != nil {
		anonKey = *anon.Plaintext
		w("Anon key (safe to ship in a browser or app): `%s`", anonKey)
		w("")
	}

	sample := "todos"
	for _, t := range tables {
		if t.Type == "table" {
			sample = t.Name
			break
		}
	}
	w("## JavaScript client")
	w("")
	w("For frontends and Node. Every call returns `{ data, error }`. Full reference: %s/docs/js-client.md", base)
	w("")
	w("```ts")
	w("import { createClient } from './tidepool.js' // download %s/sdk/tidepool.js and tidepool.d.ts, or import that URL", base)
	w("")
	w("export const tp = createClient('%s', '%s', '%s')", base, ref, anonKey)
	w("")
	w("await tp.auth.signInWithPassword({ email, password })")
	w("const { data, error } = await tp.from('%s').select('*').limit(20)", sample)
	w("await tp.from('%s').insert({ /* columns */ })", sample)
	w("tp.channel('%s').on('change', { table: '%s' }, (change) => console.log(change)).subscribe()", sample, sample)
	w("```")
	w("")

	w("## Tables")
	w("")
	if len(tables) == 0 {
		w("No tables yet. Create one with MCP `create_table` or `POST %s/api/v1/projects/%s/tables`.", base, ref)
		w("")
	}
	for _, t := range tables {
		kind := ""
		if t.Type == "view" {
			kind = " (view, read-only)"
		}
		w("### %s%s", t.Name, kind)
		w("")
		w("| column | type | notes |")
		w("| --- | --- | --- |")
		for _, c := range t.Columns {
			w("| %s | %s | %s |", c.Name, kindLabel(c), notes(c))
		}
		w("")
		w("```sh")
		w("curl '%s/rest/v1/%s/%s?select=*&limit=10' -H \"apikey: $TIDEPOOL_KEY\"", base, ref, t.Name)
		if t.Type == "table" {
			w("curl -X POST '%s/rest/v1/%s/%s' -H \"apikey: $TIDEPOOL_KEY\" -H 'Content-Type: application/json' -d '%s'", base, ref, t.Name, example(t))
		}
		w("```")
		w("")
	}

	w("## REST")
	w("")
	w("- `GET /rest/v1/%s/{table}?select=a,b&order=col.desc&limit=20&offset=0` with filters `col=op.value` (ops: eq, neq, gt, gte, lt, lte, like, ilike, is, in; `not.` negates; `in.(a,b)`; `is.null`). `count=exact` (or `Prefer: count=exact`) adds `X-Total-Count`.", ref)
	w("- Related rows (joins) follow foreign keys, in `select`, up to 3 deep: `comments(id,body)` is a list, `posts(title)` from a comment is one object or null, `author:users!author_id(name)` renames and picks the foreign key, `tags(name)` goes through a link table, `comments(count)` is `[{\"count\": n}]`. `comments.approved=eq.1`, `comments.order=id.desc` and `comments.limit=3` apply to the related rows of each row; `comments!inner(...)` drops rows without a match and `comments=is.null` keeps only those.")
	w("- `POST` an object or an array: returns the inserted rows (201). `PATCH` with filters and an object: returns updated rows. `DELETE` with filters: returns deleted rows. `select` picks what they return.")
	w("- `GET /rest/v1/%s/{table}/nearest?column=embedding&vector=[...]&k=10&metric=cosine`: vector search, rows get `_distance`.", ref)
	w("- Errors: `{\"error\": {\"code\", \"message\"}}`. A hook that rejects a write returns its own status and message.")
	w("- Foreign keys (the → columns above) are enforced: a write that points at a missing row, or a delete of a row that others still reference (unless they cascade or set null), answers 400 `foreign_key_violation`.")
	w("- Column access: clients (the anon key and end users) never see `hidden` columns and get 400 when they select, filter or order on one; they can't set `read_only` columns (400 `read_only_column`), which before hooks and the service role fill in instead.")
	w("- Read scope: on a table with an `owner` column, a client insert sets that column to the signed-in user's id, and clients only read, update, delete and receive realtime changes of their own rows (the anon key sees none and gets 401 on writes). `before_select` hooks narrow what clients read further, or deny it. An update or delete of rows outside the scope changes nothing (0 rows).")
	w("- Timestamps: a datetime column with default `created()` is set on insert; one with `updated()` is set on insert and refreshed on every REST, MCP or function update (not by raw SQL). Clients can't set either. `timestamps: true` on a new table adds `created_at` and `updated_at`.")
	w("- Validation: columns may carry Laravel-style rules (`required`, `max:120`, `email`, `in:a,b`, `unique`, `exists:table,column`, ...), checked on every insert and update after before hooks. A failing write answers 422 `{\"error\": {\"code\": \"validation_failed\", \"message\", \"fields\": {\"title\": [\"The title field is required.\"]}, \"row\"?}}` (`row` is the index in a bulk insert).")
	w("")

	w("## Auth")
	w("")
	w("`POST /auth/v1/%s/signup {email, password, data?}` and `POST /auth/v1/%s/token {email, password}` return `{access_token, token_type, expires_in, expires_at, refresh_token, user}`; `GET /auth/v1/%s/user` with the JWT returns the user. Send the anon key (`apikey` header) with signup and token. Then call REST, storage and functions with `Authorization: Bearer <access_token>`.", ref, ref, ref)
	w("Each end user has a row in the `users` table (same `id`). Signup `data` fills its columns (unknown or read-only keys answer 400 and nothing is created); the user object includes them (hidden columns excepted), plus `has_password`, `email_confirmed_at` and `identities`. `PUT /auth/v1/%s/user {data}` updates the row with the same checks as REST. Through REST, `users` is owner-scoped: an end user reads and updates only their own row; rows are created by signup and deleted with the user, never through REST. `id`, `email`, `created_at`, `last_sign_in_at` and `email_confirmed_at` are kept in sync by auth and can't be set.", ref)
	w("Access tokens last an hour. Before then, `POST /auth/v1/%s/token?grant_type=refresh_token {refresh_token}` (with the anon key) returns a new access token and a new refresh token; the old one stops working (reusing it after 30 seconds ends the session). A session ends after 30 days without a refresh. `POST /auth/v1/%s/logout` with the JWT (or `{refresh_token}`) signs out; `?scope=global` signs out everywhere.", ref, ref)
	w("")

	w("## Storage")
	w("")
	w("`PUT /storage/v1/%s/object/{bucket}/{path}` uploads (raw body or multipart `file`), `GET` downloads, `DELETE` removes. `GET /storage/v1/%s/render/{bucket}/{path}?width=&height=&format=webp&quality=&fit=cover` transforms images.", ref, ref)
	w("")
	w("Each bucket has `read_access` (`public`, `authenticated`, `owner`, `service`) and `write_access` (`owner`, `authenticated`, `service`); both default to `owner`: signed-in users only reach paths that start with their own id, `{user_id}/...`. The anon key never writes and the service role always can. End users are limited per bucket (defaults: 60 uploads per minute each, 1000 files each, 50 MB per file); going faster returns `429` with `Retry-After`.")
	w("")

	w("## Realtime")
	w("")
	w("Connect to `%s/realtime/v1/%s?apikey=KEY` (needs the realtime scope) and send JSON messages:", WebSocketURL(base), ref)
	w("")
	w("- `{\"type\":\"subscribe\",\"id\":\"s1\",\"table\":\"posts\",\"events\":[\"INSERT\",\"UPDATE\",\"DELETE\"],\"filter\":\"author_id=eq.42\"}` (table `\"*\"` for all; filter ops eq, neq, gt, gte, lt, lte, in) → `{\"type\":\"ack\",\"id\":\"s1\"}`, then `{\"type\":\"change\",\"id\":\"s1\",\"change\":{\"project\",\"table\",\"type\",\"record\",\"old_record\",\"source\",\"commit_timestamp\"}}`")
	w("- `{\"type\":\"unsubscribe\",\"id\":\"s1\"}`, `{\"type\":\"ping\"}` → `{\"type\":\"pong\"}`")
	w("- `{\"type\":\"join\",\"channel\":\"room1\",\"presence\":{\"name\":\"Ada\"}}` → every member gets `{\"type\":\"presence\",\"channel\":\"room1\",\"members\":[{\"id\",\"presence\"}]}`; `{\"type\":\"leave\",\"channel\":\"room1\"}`")
	w("- `{\"type\":\"broadcast\",\"channel\":\"room1\",\"event\":\"cursor\",\"payload\":{}}` reaches the channel's other members.")
	w("- Errors: `{\"type\":\"error\",\"id\",\"message\"}`. Limits: %d subscriptions and %d channels per connection.", realtime.MaxSubscriptions, realtime.MaxChannels)
	w("")

	w("## Functions")
	w("")
	if len(fns) == 0 {
		w("No functions yet. Create one with MCP `create_function` or `POST %s/api/v1/projects/%s/functions {slug, source}`.", base, ref)
	}
	for _, fn := range fns {
		var traits []string
		if fn.HTTP {
			access := "needs a key"
			if fn.Public {
				access = "public"
			}
			traits = append(traits, fmt.Sprintf("HTTP %s/functions/v1/%s/%s (%s)", base, ref, fn.Slug, access))
		}
		for _, h := range fn.Hooks.V {
			traits = append(traits, h.Event+" on "+h.Table)
		}
		for _, cron := range fn.Schedules.V {
			traits = append(traits, "cron "+cron+" UTC")
		}
		if !fn.Enabled {
			traits = append(traits, "disabled")
		}
		desc := ""
		if fn.Description != "" {
			desc = ": " + fn.Description
		}
		w("- `%s`%s (%s)", fn.Slug, desc, strings.Join(traits, "; "))
	}
	w("")

	w("## Hooks by table")
	w("")
	w("Writes run hooks in three phases: `before_*` (in the transaction, before the row is written: validate, reject, fill columns), `after_*` (in the same transaction, after it is written: write other tables atomically or reject to roll back), `on_*` (after commit, asynchronously: emails and external calls). A rejected write answers with the hook's status and message and changes nothing. `before_select` runs for client reads and limits which rows they see.")
	w("")
	type hook struct {
		table, event, line string
	}
	var hooked []hook
	for _, fn := range fns {
		for _, h := range fn.Hooks.V {
			line := fmt.Sprintf("- `%s` %s → `%s`", h.Table, h.Event, fn.Slug)
			if !fn.Enabled {
				line += " (disabled)"
			}
			hooked = append(hooked, hook{h.Table, h.Event, line})
		}
	}
	// By table, then in the order the hooks run.
	slices.SortStableFunc(hooked, func(a, b hook) int {
		return cmp.Or(strings.Compare(a.table, b.table), slices.Index(functions.Events, a.event)-slices.Index(functions.Events, b.event), strings.Compare(a.line, b.line))
	})
	if len(hooked) == 0 {
		w("No hooks yet.")
	}
	for _, h := range hooked {
		w("%s", h.line)
	}
	w("")
	w("Webhooks POST `{type, table, record, old_record, project, commit_timestamp}` with `X-Tidepool-Signature: sha256=<hex HMAC-SHA256 of the body with the webhook secret>`, `X-Tidepool-Event` and `X-Tidepool-Delivery`, retrying up to 3 times.")
	w("")

	b.WriteString(strings.Replace(functions.Reference, "# Tidepool functions SDK", "## Function SDK reference", 1))
	return b.String(), nil
}

// WebSocketURL turns an http(s) base URL into its ws(s) form.
func WebSocketURL(base string) string {
	if rest, ok := strings.CutPrefix(base, "https://"); ok {
		return "wss://" + rest
	}
	return "ws://" + strings.TrimPrefix(base, "http://")
}

func kindLabel(c tursodb.Column) string {
	if c.Kind == tursodb.KindVector {
		return fmt.Sprintf("vector(%d)", c.Dimensions)
	}
	return string(c.Kind)
}

func notes(c tursodb.Column) string {
	var n []string
	if c.PrimaryKey {
		n = append(n, "primary key")
	}
	if c.NotNull && !c.PrimaryKey {
		n = append(n, "required")
	}
	if c.Unique {
		n = append(n, "unique")
	}
	switch {
	case c.Auto == tursodb.AutoCreated:
		n = append(n, "set on insert")
	case c.Auto == tursodb.AutoUpdated:
		n = append(n, "set on insert and every update")
	case c.Default != nil:
		n = append(n, "default "+*c.Default)
	}
	if c.References != nil {
		n = append(n, "→ "+c.References.Table+"."+c.References.Column)
	}
	if c.Hidden {
		n = append(n, "hidden from clients")
	}
	if c.Owner {
		n = append(n, "owner (set to the signed-in user; clients only see their own rows)")
	}
	switch {
	case c.ReadOnly && c.Auto != "":
		n = append(n, "read-only for clients")
	case c.ReadOnly:
		n = append(n, "read-only for clients (set by hooks or the service role)")
	}
	if len(c.Rules) > 0 {
		n = append(n, "rules `"+strings.Join(c.Rules, "|")+"`")
	}
	return strings.Join(n, ", ")
}

func example(t tursodb.Table) string {
	var parts []string
	for _, c := range t.Columns {
		if c.PrimaryKey || c.Default != nil || c.Hidden || c.ReadOnly || c.Owner {
			continue
		}
		var v string
		switch c.Kind {
		case tursodb.KindInteger, tursodb.KindReal, tursodb.KindNumeric:
			v = "1"
		case tursodb.KindBoolean:
			v = "true"
		case tursodb.KindJSON:
			v = "{}"
		case tursodb.KindVector:
			v = "[" + strings.TrimSuffix(strings.Repeat("0.1,", max(c.Dimensions, 1)), ",") + "]"
			if c.Dimensions > 8 {
				v = "[0.1, ...]"
			}
		case tursodb.KindDatetime:
			v = `"2026-01-01T00:00:00Z"`
		case tursodb.KindDate:
			v = `"2026-01-01"`
		default:
			v = `"` + c.Name + `"`
		}
		parts = append(parts, fmt.Sprintf(`"%s": %s`, c.Name, v))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}
