# Tidepool: spec and contracts

Tidepool is a self-hosted backend-as-a-service in the spirit of Supabase, built on **Turso** (the Rust rewrite of SQLite) instead of Postgres. Every project is one Turso database file, opened in MVCC mode so writes run concurrently, and it supports vector embeddings natively (`F32_BLOB(n)` columns, `vector32()`, `vector_distance_cos/l2/dot`).

It is **agent-first**. Most users will manage their project through an AI agent using MCP or the management API, so every dashboard feature must also exist as an API endpoint and as an MCP tool. The dashboard is for humans to look, verify and tweak.

Stack: Laravel for Go (`go.laravel.com` v0.4.0; read the bundled docs, see AGENTS.md) + Inertia v3 + **Vue 3** + TypeScript + Tailwind v4 + **shadcn-vue** (custom dark theme in the Supabase/Turso style). The control-plane DB is SQLite (`storage/tidepool.sqlite`); project data lives in Turso files under `TIDEPOOL_DATA_DIR` (`storage/projects/<ref>.db`).

There is no RLS. Business logic lives in **code**: Go functions that run as HTTP endpoints ("edge functions") and as before/after hooks on row writes. That is the product's opinion: keys grant coarse scopes, and functions enforce the fine rules (for example, "a comment can only be added to a post that exists and is public").

## Already built (foundation, do not rewrite)

- `tursodb/`: the data plane. `Manager` (open/create/delete project DBs, `OnWrite` hooks, `Bus` of committed `Change`s), schema introspection (`Tables`, `Table`), DDL (`CreateTable`, `DropTable`, `RenameTable`, `AddColumn`, `RenameColumn`, `DropColumn`, `AlterColumn` by table rebuild, `CreateIndex`, `DropIndex`), row CRUD (`Select` with filters/order/limit/count/vector `Nearest`, `Insert`, `Update`, `Delete`, all run hooks per row in a transaction and publish changes), and `Run` for raw multi-statement SQL. Read `tursodb/*.go` and its test. Extend it if you must, but keep the API stable and keep `go test ./tursodb` green.
- `access/`: who is calling. Middleware `access.Account{}`, `access.Project{}` (management API and dashboard: session, account token, project token, or the dashboard's service JWT), `access.Client{}` (public surfaces: project token, owner's account token, end-user JWT, or no key), `access.Scope("data:write")`. Then `access.From(ctx)` returns the `*Principal` (`Can(scope)`, `Role()`, `Actor(source)`). `access.SignJWT` / `access.VerifyJWT` (HS256, per-project secret). `access.Deny(status, msg)` is the standard JSON error.
- `models/`: `User`, `Project` (Ref, Name, JWTSecret), `Token` (kinds account/project, roles anon/service, scopes, `NewTokenSecret`, `HashToken`), `SavedQuery`, `Function`, `FunctionLog`, `Secret`, `Webhook`, `WebhookDelivery`, plus migration `2026_12_21_000000_create_tidepool_tables`.
- `services.Services.Turso`: the `*tursodb.Manager`. Get it with `services.From(r).Turso`.
- `handlers/dashboard`: `dashboard.Render(r, "Project/Page", props)` renders a `/project/{ref}` page with the shared project props (`project`, `projects`, `token`). Routes must run `auth.Authenticate{}` + `access.Project{}`.
- Route registration is split per workstream: `routes/platform.go` (platformWeb/API/Bare) and `routes/logic.go` (logicWeb/API/Bare). Edit only your own file. `routes/api.go` is mounted under `/api`, so register `/v1/...` there and it answers at `/api/v1/...`.

## Conventions

- Every JSON error is `{"error": {"code": "...", "message": "..."}}` with the right status (use `access.Deny`). Map `tursodb.ErrInvalid` to 400/422, `tursodb.ErrNotFound` to 404, `*tursodb.RejectedError` to its Status (default 422), and `*tursodb.StatementError` to 400 with `statement_index`.
- Use `actor.Source` values: `rest`, `mcp`, `dashboard`, `function`, `sql`.
- Foreign keys are enforced (`PRAGMA foreign_keys = ON` on every connection; table rebuilds run with it off). A violation answers 400 `foreign_key_violation`; a table that others reference can't be dropped (400 naming the referencing columns).
- New migrations: add a new file with your workstream's timestamp range (platform `2026_12_21_1xxxxx_*`, logic `2026_12_21_2xxxxx_*`) and append one line to `database/migrations/migrations.go`. Never edit the foundation migration.
- When you add fields to `services.Services` or wiring in `bootstrap/app.go`, make small, targeted edits, because another agent may be editing nearby.
- Tests: feature tests in `tests/feature/` (see `tests/tests.go`). Point `TIDEPOOL_DATA_DIR` at a temp dir in tests.
- Keep `go build ./... && go vet ./... && go test ./...` green.

## Scopes

Account tokens (`tp_pat_...`) have `projects:read`, `projects:create` and `projects:delete`, and implicitly every project scope on all of the owner's projects. Project tokens (`tp_sk_...` service, `tp_anon_...` publishable) carry any of `data:read`, `data:write`, `schema:write`, `sql`, `functions:write`, `webhooks:write`, `realtime`, `auth:admin`. A new project gets an **anon** key (`data:read`, `realtime`; the plaintext is stored so the dashboard can show it; anon keys may only ever hold `data:read`, `data:write` and `realtime`, anything else is a 422 `invalid_scope` and is ignored at request time) and a **service** key (all scopes; the secret is shown once). End-user JWTs get `data:read`, `data:write` and `realtime`; functions decide the rest. Only the session user, an account token, or the dashboard JWT may manage tokens.

## Management API (`/api/v1`, Bearer token; the dashboard calls it too, with its JWT)

Account level (`access.Account{}`):
- `GET /v1/projects`; `POST /v1/projects {name}` → `{project, anon_key, service_key}` (needs `projects:create`); `PATCH /v1/projects/{ref} {name}`; `DELETE /v1/projects/{ref}` (needs `projects:delete`).

Project level (`/v1/projects/{ref}`, `access.Project{}` plus scopes):
- `GET /` → project + stats `{tables, rows, size_bytes, functions, webhooks, buckets, users}`
- `GET /tables` · `POST /tables` (body `tursodb.TableDef` `{name, columns, timestamps?, id_type?}`; without a primary key column an `id` is added, `integer` by default or `uuid` for a UUIDv7 string) · `GET /tables/{table}` · `PATCH /tables/{table} {name}` · `DELETE /tables/{table}`. Writes need `schema:write`.
- `POST /tables/{table}/columns` (`tursodb.ColumnDef`) · `PATCH /tables/{table}/columns/{column}` (a full ColumnDef runs AlterColumn; `{name}` alone renames) · `DELETE /tables/{table}/columns/{column}`
- `POST /tables/{table}/indexes {name?, columns, unique}` · `DELETE /indexes/{name}`
- `POST /sql {query, params?}` → `{results: Result[]}` or 400 `{error: {code, message, statement_index}, results}` (needs `sql`)
- `GET|POST /queries`, `PATCH|DELETE /queries/{id}`: saved SQL snippets
- `GET /database/download`, `GET|POST /backups`, `DELETE /backups/{id}`, `GET /backups/{id}/download`, `POST /backups/{id}/restore` (needs `sql`): see "Backups"
- `GET|POST /tokens`, `DELETE /tokens/{id}`: project tokens `{name, role, scopes, expires_at?}` → returns the secret once
- `GET|POST /users`, `DELETE /users/{id}`: end users (`auth:admin`); deleting a user ends their sessions
- `DELETE /users/{id}/sessions`: sign the user out everywhere → `{revoked: n}` (`auth:admin`)
- `GET|POST /buckets`, `PATCH|DELETE /buckets/{name}`, `GET /buckets/{name}/objects?prefix=`, `DELETE /buckets/{name}/objects/{path...}`
- logic workstream: `GET|POST /functions`, `GET|PATCH|DELETE /functions/{slug}`, `POST /functions/{slug}/invoke` (test run), `POST /functions/{slug}/tests`, `POST /tests`, `GET /functions/{slug}/logs`, `GET /secrets`, `PUT /secrets/{name} {value}`, `DELETE /secrets/{name}`, `GET|POST /webhooks`, `PATCH|DELETE /webhooks/{id}`, `GET /webhooks/{id}/deliveries`, `POST /webhooks/{id}/test`, `GET /openapi.json`, `GET /openapi.yaml`, `GET /llms.txt`

## Public project surfaces (Bare routes, `access.Client{}`)

- **REST** `/rest/v1/{ref}/{table}` (platform): PostgREST-style. `GET` with `select=a,b`, `order=col.desc,col2`, `limit`, `offset`, and filters `col=op.value` (ops `eq neq gt gte lt lte like ilike is in`, `not.` prefix; `in.(a,b)`; `is.null`). Send `count=exact` or `Prefer: count=exact` to get an `X-Total-Count` header. `select` embeds related rows through foreign keys, `name:table!key!inner(columns)` or `table(count)`, with `name.col=op.value`, `name.order`, `name.limit` and `name.offset` per parent row (`restapi/embeds.go`, `tursodb/relations.go`; at most 10 embeds, 3 deep, 10,000 related rows or 20 MB). `POST` takes an object or array and returns the inserted rows (201). `PATCH` with filters takes an object and returns the updated rows. `DELETE` with filters returns the deleted rows. `GET /rest/v1/{ref}/{table}/nearest?column=embedding&vector=[...]&k=10&metric=cosine` (also `POST` with a JSON body) returns rows with `_distance`. `GET /rest/v1/{ref}/` returns the OpenAPI document. Needs `data:read` / `data:write`.
- **Auth** `/auth/v1/{ref}` (platform): `POST /signup {email, password, data?}`, `POST /token {email, password}` → session `{access_token, token_type, expires_in, expires_at, refresh_token, user}`; `POST /token?grant_type=refresh_token {refresh_token}` → a new session (the refresh token rotates on every use; a session ends after 30 days without a refresh); `POST /logout[?scope=local|global|others]` with the JWT or `{refresh_token}` → 204; `GET /user` (Bearer JWT); `PUT /user {password, current_password}` → a new session (ends all other sessions). Signup, token, logout and PUT /user share the `end-user-auth` throttle (30/min). Access tokens are HS256 JWTs valid for 1h with `sub`, `email`, `role: authenticated`, `session_id`. Users live in the project DB table `_tp_users`, sessions in `_tp_sessions` (both system tables: left out of the schema, but readable with the `auth:admin` scope through REST, `GET /tables?system=true` and MCP, with secrets masked; see `tursodb/systemtables.go`. A new internal table must be added there, with its secrets, to show). Refresh tokens are opaque: session id, generation and an HMAC with the project's JWT secret; only the current one's SHA-256 is stored. Reusing the previous token within 30 s returns the current session (racing tabs); later, or any older token, revokes the session (400 `invalid_grant`).
- **Storage** `/storage/v1/{ref}` (platform): buckets (public or private) and objects on disk under `storage/objects/<ref>/<bucket>/...`. `PUT|POST /object/{bucket}/{path...}` uploads (raw body or multipart `file`), `GET` downloads, `DELETE` removes. **Image transforms** at `GET /render/{bucket}/{path...}?width=&height=&format=webp|jpeg|png&quality=1-100&fit=cover|contain|fill`. Rendered variants are cached on disk (`storage/cache/images`) with an index; the cache is capped at 1 GB by default (`TIDEPOOL_IMAGE_CACHE_BYTES`) and evicts least-recently-used first. When an object is overwritten or deleted, its variants are removed. Public bucket objects and renders are readable without a key.
- **Realtime** `/realtime/v1/{ref}` (logic): WebSocket. Auth with `?apikey=` (token or JWT). Client messages: `{"type":"subscribe","id":"s1","table":"posts"|"*","events":["INSERT","UPDATE","DELETE"],"filter":"col=eq.value"}`, `{"type":"unsubscribe","id":"s1"}`, `{"type":"ping"}`, and broadcast/presence on named channels: `{"type":"broadcast","channel":"room1","event":"cursor","payload":{}}`, `{"type":"join","channel":"room1","presence":{...}}`. Server messages: `{"type":"change","id":"s1","change":Change}`, `{"type":"broadcast",...}`, `{"type":"presence","channel","members":[...]}`, `{"type":"ack"|"error"|"pong",...}`. A connection opened with a JWT closes at the JWT's `exp` (an `error` message, then close code 4001 `token expired`) unless the client sends `{"type":"access_token","access_token":"<fresh jwt for the same user>"}` first (acked).
- **Functions** `/functions/v1/{ref}/{slug}` (logic): any method. Calls the function's `Handle`. A non-public function needs a key.
- **MCP** (logic): Streamable HTTP JSON-RPC MCP server. `/mcp` (account token: projects tools, and every project tool with a `project` argument) and `/mcp/{ref}` (project token). Tools cover all of the above: list/create projects, list/describe tables, create/alter/drop tables, columns and indexes, query rows / insert / update / delete, vector search, run SQL, list/get/create/update/delete/invoke functions and read their logs, set secrets, manage webhooks, buckets and users, and get the OpenAPI doc. Each tool has a clear description and a JSON schema.

## Go functions (logic workstream)

Users and agents write real Go source, interpreted at runtime by **yaegi** (no compile step, no restart). Restrict imports to a safe allowlist of standard library packages (strings, strconv, fmt, time, math, encoding/json, errors, sort, regexp, unicode, crypto/*, encoding/*, net/url, bytes; no os, os/exec, syscall, unsafe, net, io/fs, reflect, plugin, runtime) plus the `tidepool` SDK package. Shape:

```go
package main

import "tidepool"

// HTTP: /functions/v1/{ref}/{slug}
func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) { ... }

// Hook: attached in the function's hooks to e.g. {table: "comments", event: "before_insert"}
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	post, err := ctx.DB.First("SELECT public FROM posts WHERE id = ?", w.New["post_id"])
	if err != nil || post == nil || post["public"] != int64(1) {
		return tidepool.Reject(422, "comments can only be added to public posts")
	}
	return nil
}
```

The SDK gives the function: `ctx.DB` (Query/First/Exec in the write's transaction for hooks; Select/Insert/Update/Delete through the data plane for HTTP functions), `ctx.Env(name)` (project secrets), `ctx.Log(...)`, `ctx.User` (actor: role, user id, claims), `ctx.Fetch(...)` (outbound HTTP with a timeout), and `tidepool.Reject(status, msg)`. Before hooks may change `w.New`; after hooks run in the same transaction once the row is stored; on hooks run asynchronously off the change bus (see "Hook phases" below). Enforce timeouts and record every invocation in `function_logs`. Saving a function validates it with yaegi and stores `build_error`.

## Webhooks (logic workstream)

They subscribe to the change bus, filter by table and events, and POST `{type, table, record, old_record, project, commit_timestamp}` with headers `X-Tidepool-Signature: sha256=<hmac of the body with the webhook secret>`, `X-Tidepool-Event` and `X-Tidepool-Delivery`. They retry with backoff (3 attempts) and log each attempt in `webhook_deliveries`.

## Docs (logic workstream for generation, frontend for pages)

Per project, generated from the live schema: an OpenAPI 3.1 document (REST per table, auth, storage, functions with `http`) as JSON and YAML, and `llms.txt` (a compact Markdown guide for agents: base URL, auth, every table with columns and example calls, realtime protocol, function SDK, MCP URL).

## Dashboard (Inertia pages, Vue)

Visual direction: Supabase dashboard and supabase.com, plus turso.tech. A dark-first, near-black canvas (`#121212`/`#171717`), 1px subtle borders (`#2e2e2e`), green accent (`#3ecf8e`, emerald), small muted labels, Inter / JetBrains Mono, compact dense tables, a left icon rail plus a section sidebar. A light theme is optional. Reference image: `/Users/arno/.t3/userdata/attachments/bd5429e9-c7b7-451e-9260-5ab396a30059-03788af8-d18c-4d67-8ee2-e6147b49ef13.png`.

Shared Inertia props (all pages): `name`, `auth.user` (`{id, name, email}` or null), `flash` (`{status?, token?}`).
Project pages also get `project` (`{ref, name, created_at, api_url, anon_key}`), `projects` (`[{ref, name}]` for the switcher) and `token` (a service JWT valid for 12h; the frontend sends `Authorization: Bearer <token>` to `/api/v1/projects/{ref}/...`, `/rest/v1/{ref}/...`, `/storage/v1/...`, and `?apikey=` for realtime).

| Route | Page | Extra props | Owner |
| --- | --- | --- | --- |
| `GET /` | `Welcome` | | platform |
| `GET/POST /login`, `/register`, `POST /logout` | `Auth/Login`, `Auth/Register` | | platform |
| `GET /projects`, `POST /projects {name}` | `Projects/Index` | `projects: [{ref, name, created_at, tables, size_bytes}]` | platform |
| `GET /account/tokens`, `POST /account/tokens`, `DELETE /account/tokens/{id}` | `Account/Tokens` | `tokens: Token[]`, `scopes: string[]` | platform |
| `GET /project/{ref}` | `Project/Overview` | `stats`, `tables: Table[]` | platform |
| `GET /project/{ref}/editor/{table?}` | `Project/TableEditor` | `tables: Table[]`, `system_tables: Table[]`, `table: Table or null` (of either) | platform |
| `GET /project/{ref}/sql` | `Project/SqlEditor` | `schema: Table[]`, `queries: SavedQuery[]` | platform |
| `GET /project/{ref}/database` | `Project/Database` | `tables: Table[]` | platform |
| `GET /project/{ref}/auth` | `Project/Auth` | `users: count`, `users_table: "users" or "_tp_users"`, `providers`, `providers_elsewhere`, `callback_url`, `redirects` | platform |
| `GET /project/{ref}/storage/{bucket?}` | `Project/Storage` | `buckets`, `bucket` | platform |
| `GET /project/{ref}/api-keys` | `Project/ApiKeys` | `tokens: Token[]`, `scopes: string[]` | platform |
| `GET /project/{ref}/docs/{section?}` | `Project/Docs` | `tables: Table[]`, `section`, `openapi_url`, `llms_url`, `mcp_url` | platform |
| `GET /project/{ref}/settings` | `Project/Settings` | `backups: Backup[]`, `auto_backups: {enabled, retention}`, `max_manual` | platform |
| `GET /project/{ref}/functions` | `Project/Functions/Index` | `functions`, `secrets: [{name, created_at}]` | logic |
| `GET /project/{ref}/functions/{slug}` | `Project/Functions/Edit` | `function`, `logs`, `tables: string[]`, `sdk: string` (SDK reference as Markdown) | logic |
| `GET /project/{ref}/webhooks` | `Project/Webhooks` | `webhooks`, `deliveries`, `tables: string[]` | logic |
| `GET /project/{ref}/realtime` | `Project/Realtime` | `tables: string[]`, `realtime_url` | logic |
| `GET /project/{ref}/mcp` | `Project/Mcp` | `mcp_url`, `account_mcp_url` | logic |

`Table`, `Column`, `Change`, `Result` and so on are the JSON shapes of the `tursodb` structs. Mutations from pages go through the JSON management API (or REST), not Inertia forms, except login, register, logout, creating a project and account tokens.

Key UX: a **table editor** (a spreadsheet-like grid with inline cell editing, add/delete rows, a filter and sort bar, pagination, a side panel to add/edit columns with type pickers including vector(n) and JSON, a create-table dialog, and a row detail drawer), a **SQL editor** (CodeMirror 6 with SQL highlighting and schema-aware autocomplete, Cmd/Ctrl+Enter runs the selection or everything, multiple statements produce result tabs, a results grid with timing, saved snippets, local history, and export to CSV/JSON), a **Go function editor** (CodeMirror with Go highlighting, save/deploy with build errors shown inline, a test-invoke panel, live logs, a hook picker for table and event, and the SDK reference beside it), a realtime inspector, webhooks with a delivery log, storage with an image preview and a transform URL builder, and per-table API docs with copyable curl/fetch examples.

## JS client `@tidepool/js` (frontend workstream)

A TypeScript client in the spirit of supabase-js, in `packages/tidepool-js/` (its own package.json, tsconfig and README; zero runtime dependencies; built with `tsc` or `vite build --lib`). It is not on npm: every Tidepool install hosts it at `/sdk/tidepool.js` (an ESM bundle copied into `public/sdk/`, with `tidepool.d.ts` beside it), so people can `import { createClient } from 'https://<host>/sdk/tidepool.js'`.

```ts
import { createClient } from './tidepool.js'
const tp = createClient(TIDEPOOL_URL, PROJECT_REF, TIDEPOOL_ANON_KEY)

const { data, error, count } = await tp.from('todos').select('id,title').eq('done', false).order('created_at', { ascending: false }).limit(20)
await tp.from('todos').insert({ title: 'Ship it' }).select()
await tp.from('todos').update({ done: true }).eq('id', 1)
await tp.from('todos').delete().in('id', [1, 2])
await tp.from('docs').nearest('embedding', vector, { k: 5, metric: 'cosine' })
await tp.sql('select count(*) from todos')                       // service key only
await tp.auth.signUp({ email, password }); await tp.auth.signInWithPassword({ email, password }); tp.auth.getUser(); tp.auth.getSession(); tp.auth.refreshSession(); tp.auth.updateUser({ password, currentPassword }); tp.auth.signOut({ scope? }); tp.auth.onAuthStateChange(cb) // sessions refresh automatically
await tp.storage.from('avatars').upload('me.png', file); tp.storage.from('avatars').getPublicUrl('me.png', { transform: { width: 256, format: 'webp' } })
await tp.functions.invoke('hello', { body: { name: 'x' } })
const ch = tp.channel('room1').on('change', { table: 'todos', event: 'INSERT' }, (c) => {}).on('broadcast', { event: 'cursor' }, (m) => {}).on('presence', (members) => {}).subscribe()
ch.send({ event: 'cursor', payload: { x: 1 } }); ch.track({ user: 'me' }); tp.removeChannel(ch)
```

Every call resolves to `{ data, error }` (and never throws for API errors). Query builders are thenable. The dashboard itself uses this client to call the REST, storage and realtime APIs (dogfooding). Docs: a public docs site at `/docs/{page?}` (`Docs/Show` page, props `{page}`; platform registers the route; the frontend writes the content: getting started, JS client reference, REST, auth, storage and images, realtime, functions and hooks, webhooks, MCP and agents, tokens and scopes), with a framework-tabs code sample on the landing page like supabase.com.

## Platform actions for MCP

The platform's operations are plain Go functions that take a `context.Context` (pass the request, or a context that carries the app scope). Map their errors to HTTP with `apierr.Response(err)` (`app/apierr`), which also covers `tursodb` errors; `apierr.New(status, code, message)` builds a custom envelope.

Projects and keys (`app/projects`):
- `projects.Create(ctx, user *models.User, name string) (models.Project, anonKey, serviceKey string, err error)`: row + Turso DB + anon key + service key.
- `projects.Delete(ctx, project *models.Project) error`: row (keys, buckets, functions... cascade), Turso DB files and stored files.
- `projects.Rename(ctx, project *models.Project, name string) error`
- `projects.List(ctx, user) ([]models.Project, error)`, `projects.Find(ctx, user, ref) (models.Project, error)` (wraps `tursodb.ErrNotFound`), `projects.Summaries(ctx, user) ([]projects.Summary, error)` (`{ref, name, created_at, tables, size_bytes}`)
- `projects.DB(ctx, project) (*tursodb.DB, error)`: the project's database. Tables, columns, indexes, rows and SQL are then `db.Tables/Table/CreateTable/RenameTable/DropTable/AddColumn/RenameColumn/AlterColumn/DropColumn/CreateIndex/DropIndex/Select/Insert/Update/Delete/Run` (use `principal.Actor("mcp")` and source `"mcp"`).
- `projects.ProjectStats(ctx, project) (projects.Stats, error)`: `{tables, rows, size_bytes, functions, webhooks, buckets, users}`.
- `projects.CreateToken(ctx, project, projects.NewToken{Name, Role, Scopes, ExpiresAt}) (models.Token, secret string, error)`, `projects.Tokens(ctx, project)`, `projects.DeleteToken(ctx, project, id int64)`; account tokens: `projects.CreateAccountToken(ctx, user, projects.NewToken{...})`, `projects.AccountTokens(ctx, user)`, `projects.DeleteAccountToken(ctx, user, id)`.
- `projects.CanManage(p *access.Principal) bool`: session user, account token or dashboard JWT (who may manage keys and the project itself).

REST query parsing (`app/restapi`): `restapi.Parse(url.Values, skip ...string) (tursodb.Query, error)`, `restapi.Filters(url.Values, skip...) ([]tursodb.Filter, error)`, `restapi.ParseFilter(column, "not.in.(1,2)") (tursodb.Filter, error)` (also handy for realtime's `filter: "col=eq.value"`), `restapi.Select("a,b")`, `restapi.Order("a.desc,b")`, `restapi.Coerce(table *tursodb.Table, filters)` (turns numeric strings into numbers for numeric columns).

End users (`app/endusers`, stored in the project DB's `_tp_users`): `endusers.Create(ctx, db, endusers.NewUser{Email, Password, Data}) (endusers.User, error)` (`ErrExists`), `endusers.Authenticate(ctx, db, email, password) (endusers.User, error)` (`ErrCredentials`), `endusers.Find(ctx, db, id)`, `endusers.List(ctx, db, limit, offset)`, `endusers.Delete(ctx, db, id)` (ends their sessions), `endusers.Count(ctx, db)`, `endusers.ChangePassword(ctx, db, id, current, new)` (ends all sessions). Sessions (`_tp_sessions`): `endusers.StartSession(ctx, db, project, user, userAgent) (endusers.Session, error)` (`{access_token, token_type, expires_in, expires_at, refresh_token, user}`), `endusers.Refresh(ctx, db, project, refreshToken, userAgent)` (`ErrInvalidGrant`), `endusers.SignOut(ctx, db, sessionID, scope)`, `endusers.SignOutEverywhere(ctx, db, userID, keep) (int64, error)`.

Storage (`services.From(ctx).Objects`, an `*objects.Store`): `Buckets(ctx, project)`, `Bucket(ctx, project, name)`, `CreateBucket(ctx, project, objects.BucketInput{Name, Public, FileSizeLimit, AllowedMimeTypes})`, `UpdateBucket(ctx, project, name, input)`, `DeleteBucket(ctx, project, name)`, `Put(ctx, project, bucket models.Bucket, path string, body io.Reader, contentType string) (objects.Object, error)`, `Stat(ref, bucket, path)`, `File(ref, bucket, path) (diskPath string, objects.Object, error)`, `Remove(ref, bucket, path)`, `List(ref, bucket, prefix) ([]objects.Object, error)`, `Render(ctx, ref, bucket, path, objects.Transform{Width, Height, Format, Quality, Fit}) (objects.Rendered, error)`. `objects.CanRead(principal, bucket)` / `objects.CanWrite(principal)` apply the public-bucket rule.

Quotas (`app/quotas`): call `quotas.CheckStorage(ctx, project) error` before any write that adds data (MCP inserts/updates, function DB writes if you like); it returns `quotas.ErrStorage` once the owner's databases + files reach their cap, which `apierr.Response` turns into 507 `quota_exceeded`. `projects.Create` already enforces the project cap (`quotas.ErrProjects` → 403 `quota_exceeded`). `quotas.For(ctx, user) (quotas.Usage, error)` returns `{bytes, quota_bytes, projects, max_projects}`; `quotas.Forget(ctx, userID)` drops the cached usage after a big write.

Admins (`app/admin`): `admin.Is(ctx, user)`, `admin.Only{}` middleware.

Response shapes of the platform API: `GET /v1/projects/{ref}` → `{project, stats}`; `POST /v1/projects` → 201 `{project, anon_key, service_key}`; `POST /tokens` → 201 `{token, secret}`; `POST /signup` → 201 session, `POST /token` → 200 session; uploads → 200 `Object` `{bucket, name, size, content_type, etag, updated_at}`; deletes → 204. `PATCH`/`DELETE /v1/projects/{ref}` accept a session, an account token or the dashboard JWT (not project tokens); deleting needs `projects:delete`.

## Admin

Admins are the users whose email is listed in `TIDEPOOL_ADMIN_EMAILS` (comma-separated). Shared props now carry `auth.user` as `{id, name, email, is_admin, usage: {bytes, quota_bytes, projects, max_projects}}`, and `Projects/Index` also gets `usage` (same shape).

**Registration** has three modes, kept in the `settings` table under `registration`: `open`, `invite` (default) and `closed`. Admins can always register. `GET /register?invite=<token>` renders `Auth/Register` with `{registration: "open"|"invite"|"closed", invite: {token, email} | null}` (`invite` is null when the link is missing or no longer valid; `email` is set when the invite is locked to an address). `POST /register` takes `{name, email, password, password_confirmation, invite?}`; when the mode or invite doesn't allow it, the error is on `email`.

**Quotas**: each user has a storage cap over their projects' Turso files plus stored objects (default `TIDEPOOL_DEFAULT_QUOTA_BYTES`, 5 GB) and a project cap (default `TIDEPOOL_DEFAULT_MAX_PROJECTS`, 100); admins can override both per user (`users.quota_bytes`, `users.max_projects`). Past the storage cap, uploads and REST inserts/updates answer 507 `{"error": {"code": "quota_exceeded", ...}}`; past the project cap, creating a project fails (422 on the `name` field for the web form, 403 `quota_exceeded` for the API). Usage is measured at most every 30 seconds.

**Admin page** `GET /admin` (admins only, otherwise 403) renders `Admin/Index` with:
- `settings`: `{registration, backups: {enabled, retention}}`
- `backups`: `{count, bytes}` (every backup on disk)
- `users`: `[{id, name, email, is_admin, projects, usage_bytes, quota_bytes, max_projects, created_at}]` (effective limits, defaults filled in)
- `invites`: `[{id, token, url, email, uses, max_uses, expires_at, created_at}]` (`url` is the full `/register?invite=` link)

JSON endpoints in the web group (session + CSRF header, admins only; validation errors are Laravel's 422 `{message, errors}`):
- `PUT /admin/settings {registration}` → `{registration}`
- `PUT /admin/backups {enabled, retention}` (retention 1-90 days) → `{enabled, retention}`
- `POST /admin/invites {email?, max_uses?, expires_in_days?}` → 201 invite (same shape as above)
- `DELETE /admin/invites/{id}` → 204
- `PATCH /admin/users/{id} {quota_bytes?, max_projects?}` (send `null` to go back to the default) → the user row (same shape as `users[]`)
- `DELETE /admin/users/{id}` → 204 (removes the user and all their projects; admins can't delete themselves, 422)

## Logic API shapes (for the frontend)

- `Function`: `{id, project_id, slug, description, source, tests, http, public, hooks: [{table, event}], enabled, version, build_error, created_at, updated_at}`. `POST /functions {slug, source?, description?, http?, public?, enabled?, hooks?}` → 201 (no source uses a template; a source that doesn't build is saved with `build_error`), 409 if the slug is taken. `PATCH /functions/{slug}` takes the same fields (`slug` renames); `version` increments when the source changes.
- Function tests: `tests` is Go source with `func TestXxx(t *tidepool.T)`. `RunTests` (`functions/testrun.go`) gives every test a copy of `DB.Blank` (schema, no rows) and a `Runtime` of its own, whose `testbed` (`functions/testing.go`) records jobs and fetches. `Create`/`Update` run them first and return `TestsFailedError` (422 `tests_failed` with `report`) unless `skip_tests`. MCP requires tests with new source.
- `POST /functions/{slug}/tests` (body: unsaved changes, or `{}`) → `TestReport`; `POST /tests` → `TestReport[]`.
- `POST /functions/{slug}/invoke`: HTTP test `{method?, path?, query?, headers?, body?}` → `{status, headers, body (JSON value or text), logs: string[], error?, duration_ms}`; hook test `{event, table?, new?, old?}` → `{accepted, status, error?, new, logs, duration_ms}` (its SQL is rolled back).
- `GET /functions/{slug}/logs?limit=` → `FunctionLog[]` newest first: `{id, function_id, trigger (http|test|before_insert|...), level (log|info|error), message, status, duration_ms, created_at}`. An invocation writes its `ctx.Log` lines (`level: log`) and then a summary row.
- `GET /secrets` → `[{id, name, created_at, updated_at}]`; `PUT /secrets/{name} {value}` → the secret (never its value).
- `Webhook`: `{id, project_id, name, url, table, events, headers, enabled, created_at, updated_at}`; `POST /webhooks {url, name?, table? ("*"), events? (all), headers?, enabled?}` → 201 with an extra `secret` (shown once). `WebhookDelivery`: `{id, webhook_id, event (INSERT|UPDATE|DELETE|TEST), payload (JSON text), status_code, response, error, attempt, duration_ms, created_at}`. `POST /webhooks/{id}/test` → the delivery.
- Realtime presence: `{"type":"presence","channel","members":[{"id": "<connection id>", "presence": {...}}]}` goes to every member on join/leave. `ack` echoes the message `id` (and `channel`). Events may include `"SCHEMA"` or `"*"`.
- `on_*` hooks and webhook deliveries run from server ticks (`functions:on-hooks`, `webhooks:deliver`, every 250ms); only `serve` runs them.
- A function is compiled on its first call and stays loaded for 30 minutes after its last one; the extra interpreters that overlapping calls need go after 2 minutes (the `functions:prune` tick), and those of the old source as soon as a new version is saved.
- MCP: `/mcp/{ref}` (project token, account token or dashboard JWT) and `/mcp` (account token; adds `list_projects`, `create_project`, `delete_project`, and a required `project` argument on every other tool). Also `resources/list|read` for `tidepool://sdk`, `tidepool://schema`, `tidepool://llms.txt`, `tidepool://openapi.json`. Row tools return `{"rows": [...]}` (`select_rows` adds `total` with `count`; `insert_rows`/`update_rows`/`delete_rows` add `count`). Arguments a tool doesn't take are refused with the list of valid ones (on `/mcp/{ref}` a `project` equal to the endpoint's ref is accepted). Failures explain the fix: `validation_failed` lists `fields`, a hook rejection names its function, event and status, scope errors name the key's scopes. `issue_user_token {id|email}` (`auth:admin`) returns an end user's session for testing REST as them; `sign_out_user {id|email}` ends all of their sessions; `invoke_function` takes `user: {role, id, email, claims}` to run as a client.

## Column access

Field-level rules for clients, Tidepool's alternative to RLS for columns. Clients are the anon key and end-user JWTs (`Actor.Role` `anon` or `authenticated`); the service role, account and service tokens, the dashboard JWT, functions and hooks are trusted and see and set everything.

- `hidden`: never shown to clients. It is stripped from REST rows (select, nearest, and the rows returned by insert/update/delete), MCP rows for an anon project token, and realtime `record`/`old_record` for client connections; a client realtime filter on it never matches. Selecting, filtering or ordering on it as a client is a 400, as if the column didn't exist. It is left out of the OpenAPI document; llms.txt marks it. Webhooks and after hooks receive full rows.
- `read_only`: clients can't set it. A client insert or update that contains it answers 400 `{"error": {"code": "read_only_column", "message": "column X is read-only; it is set by hooks or the service role"}}`. The check runs before the before hooks, so a hook can fill it (slugs, author ids, computed scores).
- `owner`: the end user a row belongs to; see "Read scope".
- Stored in the project database's internal `_tp_column_meta(table_name, column_name, hidden, read_only, owner, ...)` table, kept in step with table and column renames and drops, including raw SQL (`db.Run`: `ALTER TABLE ... RENAME [COLUMN]` is parsed and applied on the statement's connection; once the SQL has run, meta of tables and columns that no longer exist is removed, so a create-copy-drop-rename rebuild keeps the flags of surviving columns). Raw SQL inside a hook's transaction (`ctx.DB.Exec` in a before/after hook) is not tracked.
- A table rename (API, MCP or raw SQL) also renames the table in function hooks (`{table, event}`) and webhook table filters (`Manager.OnTableRename`, wired to `projects.RenameTableReferences`).
- `tursodb.Column` and `tursodb.ColumnDef` carry `hidden` and `read_only`; `CreateTable`, `AddColumn` and `AlterColumn` apply them, `db.SetColumnAccess(ctx, table, column, hidden, readOnly *bool)` changes them without a rebuild. `Query.Actor` says who reads (its zero value is trusted); `Insert`, `Update` and `Delete` use their actor.
- API: `PATCH /api/v1/projects/{ref}/tables/{table}/columns/{column}` with only `{hidden?, read_only?}` sets the flags without a rebuild. MCP: `set_column_access`, and `hidden`/`read_only` in `create_table`, `add_column` and `alter_column`.

## Read scope

Hooks only run on writes, so reads are scoped separately, for clients only (`Actor.Role` `anon` or `authenticated`: the anon key and end-user JWTs, on REST, realtime and MCP with an anon project token). The service role, account and service tokens, the dashboard JWT, functions and hooks are never scoped. A client's scope is the AND of:

- **The owner column** (`Column.owner`, `ColumnDef.owner`, `_tp_column_meta.owner`): at most one per table, type `text` or `uuid`. A client insert sets it to `Actor.UserID` before the before hooks; a client may not send it (400 `read_only_column`, "column X is the owner column; it is set to the signed-in user"); the scope is `owner = user id`. The anon key (no user id) matches no rows and gets 401 `rejected` ("sign in to change X ...") on insert, update and delete. Hooks and trusted callers set it freely. `db.SetColumnOwner(ctx, table, column, owner bool)`; API `PATCH .../columns/{column} {owner}` (no rebuild); MCP `set_column_access` `owner`, and `owner` in `create_table`, `add_column` and `alter_column`. The OpenAPI document marks it `readOnly` and leaves it out of insert schemas; llms.txt notes it.
- **`before_select` hooks**: a function hook event (`w.Op == "select"`, `w.Phase == "before"`, no rows). SDK: `w.Where(column, value)`, `w.Filter(column, op, value)` (`eq neq gt gte lt lte in is`), `w.Or(conds...)` with `tidepool.Eq/Neq/Gt/Gte/Lt/Lte/In/Is` (type `tidepool.Cond`). Each call adds one group; a row is in scope when every group has a matching condition. `tidepool.Reject` denies the read with its status; other errors (422), timeouts (504) and conditions on unknown columns or with other operators (500) deny it too. Successful runs are only logged when they log lines. A hook test (`POST .../invoke {"event": "before_select", "table", "user"?}`) returns the conditions as `scope: [[{column, op, value}]]`.

Where it applies: `db.Select` (REST select with count/order/paging, `nearest`, MCP `select_rows`/`vector_search` for anon tokens) adds the scope to its WHERE; client `Update`/`Delete` only match rows in scope (others are untouched, 0 rows); realtime (below). Related rows (`select=comments(id)`) apply the scope and hidden columns of every table they read, link tables included, also when they only filter (`!inner`, `is.null`) or count. Foreign-key `exists:` rules and `unique` don't apply it.

In tursodb: `Scope [][]Filter` (groups ANDed, filters within a group ORed), `Manager.OnRead(func(ctx, *Read) error)` registers read hooks (`Read{Project, Table, Actor, Scope}`; functions registers `Runtime.Read`), `db.ReadScope(ctx, table, actor)` returns the owner condition plus the hooks' groups (nil for trusted actors), `Scope.Match(record)` and `Filter.Match(record)` apply it in memory the way SQL would, and `Scope.Visible(change)` filters a `Change`.

Realtime: `Hub.Serve(w, r, ref, actor tursodb.Actor)`. A client connection computes its scope of a table once, when it subscribes to it (a rejection refuses the subscription with an `error` carrying the hook's message), or at the first change for `"*"` subscriptions; it is dropped on a `SCHEMA` change of the table and when the connection re-authenticates (`conn.authenticate(actor)`). A change is delivered when its `record` is in scope; when only `old_record` is (the row left the scope) it is delivered with `record: null`; a row that entered the scope comes with `old_record: null`. Changes without records (raw SQL) are delivered as before. The subscription's own filter is applied after the scope.

## Column validation rules

Laravel-style rules per column, so simple validation needs no hook. They live in `_tp_column_meta.rules` (a JSON array of strings) and show as `Column.rules` (always an array) and `ColumnDef.rules`.

- Rules: `required`, `nullable`, `string`, `integer`, `numeric`, `boolean`, `array`, `json`, `date`, `email`, `url`, `uuid`, `alpha`, `alpha_num`, `alpha_dash`, `lowercase`, `uppercase`, `min:N`, `max:N`, `between:A,B`, `size:N`, `gt:N`, `gte:N`, `lt:N`, `lte:N` (string length, number value for numeric columns or rules, or item count for arrays), `regex:/pattern/flags` (flags `i`, `m`, `s`), `in:a,b`, `not_in:a,b`, `starts_with:a,b`, `ends_with:a,b`, `exists:table,column` (column defaults to the rule's own column), `unique` (in the column's table, ignoring the row being updated).
- Rules are checked when saved: an unknown or malformed rule is a 400 that lists the valid rules.
- Every data-plane `Insert` and `Update` checks them, for every role (REST, MCP, the JS client, the dashboard, functions' `ctx.DB.Insert/Update`); raw SQL skips them. Order: the client `read_only` check, before hooks, rules, the write, after hooks, so hooks can fill in values first. On update only the columns in the update are checked, except `required`, which also fails when a column left out is null in the stored row. `exists` and `unique` run inside the write's transaction.
- A failing write answers 422 `{"error": {"code": "validation_failed", "message": "The title field is required. (and 1 more error)", "fields": {"title": ["The title field is required."], "price": ["The price field must be at least 0."]}, "row": 1}}`, with Laravel's messages; `row` is the index of the failing record in a bulk insert. In Go this is `*tursodb.ValidationError`.
- API: `PATCH /api/v1/projects/{ref}/tables/{table}/columns/{column}` with only `{rules}` (optionally with `hidden`/`read_only`) saves them without a rebuild; `rules` is also accepted by `POST /tables`, `POST /columns` and full column changes. `db.SetColumnRules(ctx, table, column, rules)`. MCP: `set_column_rules`, and `rules` in `create_table`, `add_column` and `alter_column`.
- The OpenAPI document maps rules to JSON Schema (`minLength`/`maxLength`, `minimum`/`maximum`, `exclusiveMinimum`/`exclusiveMaximum`, `minItems`/`maxItems`, `pattern`, `enum`, `format` email/uri/uuid, and `required` on the insert schema); llms.txt lists each column's rules.

## Hook phases

A function attaches to table writes with `hooks: [{table, event}]` (table `"*"` for all). `before_select` scopes client reads (see "Read scope"). Write events come in three phases:

| Phase | Events | Runs | May |
| --- | --- | --- | --- |
| before | `before_insert`, `before_update`, `before_delete` | in the write's transaction, before the row is written | validate, `Reject` (nothing is written), change `w.New` (including read-only columns) |
| after | `after_insert`, `after_update`, `after_delete` | in the same transaction, after the row is written; `w.New` is the stored row (with id and defaults), `w.Old` the previous one | write other tables with `ctx.DB` (atomic with the write), `Reject` to roll everything back |
| on | `on_insert`, `on_update`, `on_delete` | after commit, asynchronously off the change bus, best effort | external side effects (email, `ctx.Fetch`); errors are only logged |

- In before and after hooks, `ctx.DB.Query/First/Exec` and `ctx.DB.Select/Insert/Update/Delete` all run in the write's transaction. Data-plane writes run that table's hooks too and are published (realtime, webhooks, on hooks) only after the outer commit. Nesting deeper than 8 levels fails with 422 ("hooks nested writes more than 8 levels deep").
- In tursodb: `Write.Phase` is `"before"` or `"after"`; hooks registered with `Manager.OnWrite` run in both phases. A write's transaction travels in the hook's context, so `db.Insert/Update/Delete(ctx, ...)` from a hook joins it; `db.DryRun(ctx, fn)` runs writes in a transaction that is always rolled back.
- Existing `after_*` hooks were renamed to `on_*` by migration `2026_12_21_200000_rename_after_hooks`, keeping their asynchronous behaviour.
- `GET /api/v1/projects/{ref}/hooks` (and MCP `list_hooks`) → `[{table, event, phase, op, function, enabled, build_error}]` sorted by table and run order. The `Project/Functions/Index` page also gets `hooks` (same shape) and `templates: [{name, description, source, http, hooks}]`; `POST /functions {slug, template}` starts from a template (`http`, `hook`, `webshop-orders`, `notify`).

## Timestamps

- `CreateTable` with `timestamps: true` adds `created_at` and `updated_at`, both `DATETIME NOT NULL` with ISO-8601 UTC values (`strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`, the same as `now()`).
- Two friendly defaults for datetime (and date) columns: `created()` sets the time on insert (like `now()`); `updated()` sets it on insert and refreshes it on every data-plane `Update` of the row (REST, MCP, the JS client, the dashboard, functions and nested hook writes), unless the update sets that column itself as a trusted caller. Any datetime column may use them (`published_at` with `created()`, `last_edited` with `updated()`), and `created_at`/`updated_at` may be renamed. Raw SQL updates don't refresh `updated()` columns. In SQL both defaults are the ISO now expression.
- The behaviour is kept in `_tp_column_meta.auto` (`created`, `updated` or empty), so renames keep it, and shows as `Column.auto`: `"created"`, `"updated"` or `null`. `ColumnDef`, `add_column` and `alter_column` take it as `default: "created()"` or `"updated()"`; a column's `Def()` round-trips it.
- A column that becomes automatic is also made `read_only`, so clients can't set it (400 `read_only_column`); turning `read_only` off afterwards sticks. The OpenAPI document marks them `readOnly` and leaves them out of insert schemas; llms.txt notes them.
- Adding a column whose default is an expression (`now()`, `created()`, `updated()`, `(...)`) to an existing table rebuilds the table, since SQLite can only add constant defaults in place; existing rows get the time of the change.

## Backups

Owner's call: downloads and backups exist, but automatic backups are **off by default** (a single-user install is usually backed up by its host).

- **Snapshots** (`db.Snapshot(ctx, path)`): `VACUUM INTO` copies one consistent MVCC read snapshot (including commits still in the `-log`) while writers carry on; the copy is then switched to WAL, checkpointed, and its header marked as a rollback-journal database (bytes 18/19 = 1), so it is a plain SQLite file that `sqlite3` opens. `tursodb.CheckSQL` still refuses `VACUUM INTO` in user SQL.
- **Download**: `GET /api/v1/projects/{ref}/database/download` (and `/project/{ref}/database/download` for the session) streams a fresh snapshot as `<ref>-<YYYYMMDD-HHMMSS>.db`. Needs `sql` (session, account token, dashboard JWT, or a project token with `sql`).
- **Storage**: `TIDEPOOL_STORAGE_DIR/backups/<ref>/<id>.db`, `id` = `<YYYYMMDD-HHMMSS.mmm>-<kind>`. `Backup` = `{id, kind: auto|manual|pre_restore, created_at, size_bytes}`. Kept: `auto` per the retention setting, `manual` the last 10, `pre_restore` the last 3. `projects.Delete` removes them.
- **Automatic**: the `settings` row `backups` (JSON `{enabled, retention}`, default `{false, 7}`), changed on the Admin page. The `backups:auto` server tick (every 10 minutes) backs up each project whose newest `auto` backup is about a day old.
- **Restore** (`POST /backups/{id}/restore` → `{restored, safety_backup}`): takes a `pre_restore` backup, then `Manager.Restore` closes the project's pool (waiting for running statements; `Open` waits meanwhile), swaps the file in, reopens it in MVCC mode and publishes a `SCHEMA` change. The dashboard asks the user to type the project name.
- **Quota**: backups don't count toward the user's storage quota: automatic ones are the admin's choice and every kind is capped, so the admin sizes the disk for them.
- MCP (`sql` scope): `list_backups` (`{backups: [... with download_url], automatic, manual_limit}`), `create_backup`, `restore_backup` (destructive), `delete_backup`. Saved queries: `list_saved_queries`, `create_saved_query {name, sql}`, `update_saved_query {id, name?, sql?}`, `delete_saved_query {id}`.
