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
- New migrations: add a new file with your workstream's timestamp range (platform `2026_12_21_1xxxxx_*`, logic `2026_12_21_2xxxxx_*`) and append one line to `database/migrations/migrations.go`. Never edit the foundation migration.
- When you add fields to `services.Services` or wiring in `bootstrap/app.go`, make small, targeted edits, because another agent may be editing nearby.
- Tests: feature tests in `tests/feature/` (see `tests/tests.go`). Point `TIDEPOOL_DATA_DIR` at a temp dir in tests.
- Keep `go build ./... && go vet ./... && go test ./...` green.

## Scopes

Account tokens (`tp_pat_...`) have `projects:read`, `projects:create` and `projects:delete`, and implicitly every project scope on all of the owner's projects. Project tokens (`tp_sk_...` service, `tp_anon_...` publishable) carry any of `data:read`, `data:write`, `schema:write`, `sql`, `functions:write`, `webhooks:write`, `realtime`, `auth:admin`. A new project gets an **anon** key (`data:read`, `realtime`; the plaintext is stored so the dashboard can show it) and a **service** key (all scopes; the secret is shown once). End-user JWTs get `data:read`, `data:write` and `realtime`; functions decide the rest. Only the session user, an account token, or the dashboard JWT may manage tokens.

## Management API (`/api/v1`, Bearer token; the dashboard calls it too, with its JWT)

Account level (`access.Account{}`):
- `GET /v1/projects`; `POST /v1/projects {name}` → `{project, anon_key, service_key}` (needs `projects:create`); `PATCH /v1/projects/{ref} {name}`; `DELETE /v1/projects/{ref}` (needs `projects:delete`).

Project level (`/v1/projects/{ref}`, `access.Project{}` plus scopes):
- `GET /` → project + stats `{tables, rows, size_bytes, functions, webhooks, buckets, users}`
- `GET /tables` · `POST /tables` (body `tursodb.TableDef`) · `GET /tables/{table}` · `PATCH /tables/{table} {name}` · `DELETE /tables/{table}`. Writes need `schema:write`.
- `POST /tables/{table}/columns` (`tursodb.ColumnDef`) · `PATCH /tables/{table}/columns/{column}` (a full ColumnDef runs AlterColumn; `{name}` alone renames) · `DELETE /tables/{table}/columns/{column}`
- `POST /tables/{table}/indexes {name?, columns, unique}` · `DELETE /indexes/{name}`
- `POST /sql {query, params?}` → `{results: Result[]}` or 400 `{error: {code, message, statement_index}, results}` (needs `sql`)
- `GET|POST /queries`, `PATCH|DELETE /queries/{id}`: saved SQL snippets
- `GET|POST /tokens`, `DELETE /tokens/{id}`: project tokens `{name, role, scopes, expires_at?}` → returns the secret once
- `GET|POST /users`, `DELETE /users/{id}`: end users (`auth:admin`)
- `GET|POST /buckets`, `PATCH|DELETE /buckets/{name}`, `GET /buckets/{name}/objects?prefix=`, `DELETE /buckets/{name}/objects/{path...}`
- logic workstream: `GET|POST /functions`, `GET|PATCH|DELETE /functions/{slug}`, `POST /functions/{slug}/invoke` (test run), `GET /functions/{slug}/logs`, `GET /secrets`, `PUT /secrets/{name} {value}`, `DELETE /secrets/{name}`, `GET|POST /webhooks`, `PATCH|DELETE /webhooks/{id}`, `GET /webhooks/{id}/deliveries`, `POST /webhooks/{id}/test`, `GET /openapi.json`, `GET /openapi.yaml`, `GET /llms.txt`

## Public project surfaces (Bare routes, `access.Client{}`)

- **REST** `/rest/v1/{ref}/{table}` (platform): PostgREST-style. `GET` with `select=a,b`, `order=col.desc,col2`, `limit`, `offset`, and filters `col=op.value` (ops `eq neq gt gte lt lte like ilike is in`, `not.` prefix; `in.(a,b)`; `is.null`). Send `count=exact` or `Prefer: count=exact` to get an `X-Total-Count` header. `POST` takes an object or array and returns the inserted rows (201). `PATCH` with filters takes an object and returns the updated rows. `DELETE` with filters returns the deleted rows. `GET /rest/v1/{ref}/{table}/nearest?column=embedding&vector=[...]&k=10&metric=cosine` (also `POST` with a JSON body) returns rows with `_distance`. `GET /rest/v1/{ref}/` returns the OpenAPI document. Needs `data:read` / `data:write`.
- **Auth** `/auth/v1/{ref}` (platform): `POST /signup {email, password, data?}`, `POST /token {email, password}` → `{access_token, token_type, expires_in, user}`, `GET /user` (Bearer JWT). Users live in the project DB table `_tp_users` (internal, hidden from the schema).
- **Storage** `/storage/v1/{ref}` (platform): buckets (public or private) and objects on disk under `storage/objects/<ref>/<bucket>/...`. `PUT|POST /object/{bucket}/{path...}` uploads (raw body or multipart `file`), `GET` downloads, `DELETE` removes. **Image transforms** at `GET /render/{bucket}/{path...}?width=&height=&format=webp|jpeg|png&quality=1-100&fit=cover|contain|fill`. Rendered variants are cached on disk (`storage/cache/images`) with an index; the cache is capped at 1 GB by default (`TIDEPOOL_IMAGE_CACHE_BYTES`) and evicts least-recently-used first. When an object is overwritten or deleted, its variants are removed. Public bucket objects and renders are readable without a key.
- **Realtime** `/realtime/v1/{ref}` (logic): WebSocket. Auth with `?apikey=` (token or JWT). Client messages: `{"type":"subscribe","id":"s1","table":"posts"|"*","events":["INSERT","UPDATE","DELETE"],"filter":"col=eq.value"}`, `{"type":"unsubscribe","id":"s1"}`, `{"type":"ping"}`, and broadcast/presence on named channels: `{"type":"broadcast","channel":"room1","event":"cursor","payload":{}}`, `{"type":"join","channel":"room1","presence":{...}}`. Server messages: `{"type":"change","id":"s1","change":Change}`, `{"type":"broadcast",...}`, `{"type":"presence","channel","members":[...]}`, `{"type":"ack"|"error"|"pong",...}`.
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

The SDK gives the function: `ctx.DB` (Query/First/Exec in the write's transaction for hooks; Select/Insert/Update/Delete through the data plane for HTTP functions), `ctx.Env(name)` (project secrets), `ctx.Log(...)`, `ctx.User` (actor: role, user id, claims), `ctx.Fetch(...)` (outbound HTTP with a timeout), and `tidepool.Reject(status, msg)`. Before hooks may change `w.New`. After hooks run asynchronously off the change bus. Enforce timeouts and record every invocation in `function_logs`. Saving a function validates it with yaegi and stores `build_error`.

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
| `GET /project/{ref}/editor/{table?}` | `Project/TableEditor` | `tables: Table[]`, `table: Table or null` | platform |
| `GET /project/{ref}/sql` | `Project/SqlEditor` | `schema: Table[]`, `queries: SavedQuery[]` | platform |
| `GET /project/{ref}/database` | `Project/Database` | `tables: Table[]` | platform |
| `GET /project/{ref}/auth` | `Project/Auth` | `users: [...]` | platform |
| `GET /project/{ref}/storage/{bucket?}` | `Project/Storage` | `buckets`, `bucket` | platform |
| `GET /project/{ref}/api-keys` | `Project/ApiKeys` | `tokens: Token[]`, `scopes: string[]` | platform |
| `GET /project/{ref}/docs/{section?}` | `Project/Docs` | `tables: Table[]`, `section`, `openapi_url`, `llms_url`, `mcp_url` | platform |
| `GET /project/{ref}/settings` | `Project/Settings` | | platform |
| `GET /project/{ref}/functions` | `Project/Functions/Index` | `functions`, `secrets: [{name, created_at}]` | logic |
| `GET /project/{ref}/functions/{slug}` | `Project/Functions/Edit` | `function`, `logs`, `tables: string[]`, `sdk: string` (SDK reference as Markdown) | logic |
| `GET /project/{ref}/webhooks` | `Project/Webhooks` | `webhooks`, `deliveries`, `tables: string[]` | logic |
| `GET /project/{ref}/realtime` | `Project/Realtime` | `tables: string[]`, `realtime_url` | logic |
| `GET /project/{ref}/mcp` | `Project/Mcp` | `mcp_url`, `account_mcp_url` | logic |

`Table`, `Column`, `Change`, `Result` and so on are the JSON shapes of the `tursodb` structs. Mutations from pages go through the JSON management API (or REST), not Inertia forms, except login, register, logout, creating a project and account tokens.

Key UX: a **table editor** (a spreadsheet-like grid with inline cell editing, add/delete rows, a filter and sort bar, pagination, a side panel to add/edit columns with type pickers including vector(n) and JSON, a create-table dialog, and a row detail drawer), a **SQL editor** (CodeMirror 6 with SQL highlighting and schema-aware autocomplete, Cmd/Ctrl+Enter runs the selection or everything, multiple statements produce result tabs, a results grid with timing, saved snippets, local history, and export to CSV/JSON), a **Go function editor** (CodeMirror with Go highlighting, save/deploy with build errors shown inline, a test-invoke panel, live logs, a hook picker for table and event, and the SDK reference beside it), a realtime inspector, webhooks with a delivery log, storage with an image preview and a transform URL builder, and per-table API docs with copyable curl/fetch examples.

## JS client `@tidepool/js` (frontend workstream)

A TypeScript client in the spirit of supabase-js, in `packages/tidepool-js/` (its own package.json, tsconfig and README; zero runtime dependencies; built with `tsc` or `vite build --lib`). It is published two ways: as an npm-ready package, and hosted by every Tidepool install at `/sdk/tidepool.js` (an ESM bundle copied into `public/sdk/`, with `tidepool.d.ts` beside it), so people can `import { createClient } from 'https://<host>/sdk/tidepool.js'`.

```ts
import { createClient } from '@tidepool/js'
const tp = createClient(TIDEPOOL_URL, PROJECT_REF, TIDEPOOL_ANON_KEY)

const { data, error, count } = await tp.from('todos').select('id,title').eq('done', false).order('created_at', { ascending: false }).limit(20)
await tp.from('todos').insert({ title: 'Ship it' }).select()
await tp.from('todos').update({ done: true }).eq('id', 1)
await tp.from('todos').delete().in('id', [1, 2])
await tp.from('docs').nearest('embedding', vector, { k: 5, metric: 'cosine' })
await tp.sql('select count(*) from todos')                       // service key only
await tp.auth.signUp({ email, password }); await tp.auth.signInWithPassword({ email, password }); tp.auth.getUser(); tp.auth.signOut(); tp.auth.onAuthStateChange(cb)
await tp.storage.from('avatars').upload('me.png', file); tp.storage.from('avatars').getPublicUrl('me.png', { transform: { width: 256, format: 'webp' } })
await tp.functions.invoke('hello', { body: { name: 'x' } })
const ch = tp.channel('room1').on('change', { table: 'todos', event: 'INSERT' }, (c) => {}).on('broadcast', { event: 'cursor' }, (m) => {}).on('presence', (members) => {}).subscribe()
ch.send({ event: 'cursor', payload: { x: 1 } }); ch.track({ user: 'me' }); tp.removeChannel(ch)
```

Every call resolves to `{ data, error }` (and never throws for API errors). Query builders are thenable. The dashboard itself uses this client to call the REST, storage and realtime APIs (dogfooding). Docs: a public docs site at `/docs/{page?}` (`Docs/Show` page, props `{page}`; platform registers the route; the frontend writes the content: getting started, JS client reference, REST, auth, storage and images, realtime, functions and hooks, webhooks, MCP and agents, tokens and scopes), with a framework-tabs code sample on the landing page like supabase.com.
