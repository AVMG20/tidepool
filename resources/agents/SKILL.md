---
name: tidepool
description: Build app backends on Tidepool ({{BASE}}), an agent-first backend on Turso with REST, auth, realtime, storage, vector search and Go hooks. Use when an app's data, users, files or business rules live in a Tidepool project, or when asked to create tables, hooks, functions or frontend code that talks to Tidepool.
---

# Tidepool

Tidepool gives each project its own Turso (SQLite-compatible) database with a REST API per table, end-user auth, realtime, file storage with image resizing, webhooks and Go functions. There is no row-level security: **rules live in Go hooks**, and you manage everything over MCP.

## 1. Connect

Ask the user for a token if you don't have MCP tools named `create_table`, `list_tables` etc. yet:

- One project: `{{BASE}}/mcp/<ref>` with a project service key (`tp_sk_…`, dashboard → API keys).
- All projects (can create projects): `{{BASE}}/mcp` with an account token (`tp_pat_…`, dashboard → Account tokens).

```bash
claude mcp add --transport http tidepool {{BASE}}/mcp/<ref> --header "Authorization: Bearer tp_sk_..."
```

Then call `get_llms_txt`: the project's URLs, anon key and every table with example calls.

## 2. Model the data

```text
create_table { name: "posts", id_type: "uuid", timestamps: true, columns: [
  { name: "title",     type: "text", not_null: true, rules: ["required", "max:120"] },
  { name: "public",    type: "boolean", default: false },
  { name: "author_id", type: "uuid", owner: true }
]}
```

- Types: text, integer, real, numeric, boolean, json, datetime, date, uuid, blob, vector (with `dimensions`).
- `id_type`: `integer` (default) or `uuid`. `timestamps: true` adds `created_at` and `updated_at`.
- Column flags: `rules` (Laravel-style: `required|email|max:255|exists:users,id`), `read_only` (only hooks set it), `hidden` (clients never see it), `owner` (stamped with the signed-in user; users only see and change their own rows), `references` (enforced foreign key).

Details: [{{BASE}}/docs/getting-started.md]({{BASE}}/docs/getting-started.md)

## 3. Put the rules in hooks

A hook is a Go function attached to a table event. Pick the phase:

| You need to | Event | Notes |
| --- | --- | --- |
| validate or fill in values | `before_insert`, `before_update`, `before_delete` | change `w.New`, or `tidepool.Reject(422, "…")` |
| write to other tables atomically | `after_insert`, `after_update`, `after_delete` | same transaction; a Reject rolls everything back |
| quick side effects | `on_insert`, `on_update`, `on_delete` | after commit, async, can't reject, run once |
| email, embeddings, slow or retryable work | `after_*` hook calling `ctx.Queue("slug", payload)` | runs that function's `func Job` in the background with retries, only if the write commits |
| limit which rows users can read | `before_select` | add filters for this reader, or reject |

```go
package main

import "tidepool"

// Comments may only be added to public posts.
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	post, err := ctx.DB.First("SELECT public FROM posts WHERE id = ?", w.New["post_id"])
	if err != nil {
		return err
	}
	if post == nil || post["public"] != int64(1) {
		return tidepool.Reject(422, "you can only comment on public posts")
	}
	return nil
}
```

```text
create_function { slug: "comments-guard", source: "<the Go code>", tests: "<the tests>", hooks: [{ table: "comments", event: "before_insert" }] }
```

New source needs passing tests. Each runs on an empty copy of the project's database, before anything is deployed:

```go
package main

import "tidepool"

func TestOnlyPublicPosts(t *tidepool.T) {
	t.Seed("posts", map[string]any{"public": true}, map[string]any{"public": false})
	reader := t.As(tidepool.User{ID: "u1"})
	t.Equal(reader.Insert("comments", map[string]any{"post_id": 1}).Status, 201)
	t.Equal(reader.Insert("comments", map[string]any{"post_id": 2}).Status, 422)
}
```

Always read the SDK reference before writing a function (its Testing section lists what `t` can do). Call `run_tests` after a schema change, and `invoke_function` to try a function on real data (a hook's writes are rolled back).

For timed work, give a function with `func Job(ctx *tidepool.Context, job *tidepool.Job) error` some `schedules` (cron in UTC, e.g. `["*/15 * * * *"]`); each firing queues a job. Test it with `t.Job(payload)` and check `list_jobs` for failures.

- Hooks and the write lifecycle: [{{BASE}}/docs/hooks.md]({{BASE}}/docs/hooks.md)
- Function SDK (Context, DB, Write, Reject, Fetch, imports): [{{BASE}}/docs/functions-sdk.md]({{BASE}}/docs/functions-sdk.md)
- HTTP functions, background jobs and schedules: [{{BASE}}/docs/functions.md]({{BASE}}/docs/functions.md)

## 4. Build the frontend with the JS client

```ts
import { createClient } from './tidepool.js' // download {{BASE}}/sdk/tidepool.js and tidepool.d.ts, or import that URL

export const tp = createClient('{{BASE}}', '<ref>', '<anon key>')

await tp.auth.signInWithPassword({ email, password }) // stays signed in; tokens refresh themselves
const { data, error } = await tp.from('posts').select('*').eq('public', true).order('created_at', { ascending: false })
await tp.from('posts').insert({ title: 'Hello' })

tp.channel('posts')
  .on('change', { table: 'posts' }, (change) => console.log(change.type, change.record))
  .subscribe()
```

Every call returns `{ data, error }` and never throws. Only the anon key goes in frontend code; service keys stay on servers.

- JS client reference: [{{BASE}}/docs/js-client.md]({{BASE}}/docs/js-client.md)
- Auth: [{{BASE}}/docs/auth.md]({{BASE}}/docs/auth.md) · Realtime: [{{BASE}}/docs/realtime.md]({{BASE}}/docs/realtime.md) · Storage: [{{BASE}}/docs/storage.md]({{BASE}}/docs/storage.md)

## 5. Check your work

- `describe_table`, then insert a sample row and read it back.
- Act as a real user: `create_user`, `issue_user_token`, then call REST with that token. MCP itself runs as a trusted service and bypasses `owner`, `read_only`, `hidden` and `before_select`.
- Raw SQL (`run_sql`) skips hooks, rules and `updated()` columns; use the row tools for data.
- `get_project_logs { level: "error" }` lists what failed lately: client API requests, functions, jobs and webhook deliveries.

## Everything else

- All pages, one line each: [{{BASE}}/llms.txt]({{BASE}}/llms.txt)
- Every page in one file: [{{BASE}}/llms-full.txt]({{BASE}}/llms-full.txt)
- MCP tools and setup for other agents: [{{BASE}}/docs/mcp.md]({{BASE}}/docs/mcp.md)
