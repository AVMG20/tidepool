# Go functions & hooks

Functions hold a project's business logic as plain Go. Tidepool interprets them at runtime, so saving a function deploys it: no build step, no restart.

## Writing a function

A function is a `package main` file that imports `tidepool`. Define `Handle` to serve HTTP, `Hook` to run on row writes, `Job` to run queued jobs and schedules, or any mix of them.

```go
package main

import "tidepool"

func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {
	return map[string]any{"hello": "world"}, nil
}

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	return nil
}

func Job(ctx *tidepool.Context, job *tidepool.Job) error {
	return nil
}
```

Each function has a `slug`, and the switches `http` (serve `Handle`), `public` (allow calls without a key), `enabled`, a list of `hooks` and a list of `schedules`.

## Creating a function

Use the **Functions** page, or `POST` the source to the management API (scope `functions:write`).

```bash
curl -X POST https://your-tidepool.example.com/api/v1/projects/<ref>/functions \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{
    "slug": "hello",
    "http": true,
    "public": true,
    "source": "package main\n\nimport \"tidepool\"\n\nfunc Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {\n\treturn \"hi\", nil\n}\n"
  }'
```

Saving validates the source. A function that doesn't compile is still saved, with the message in `build_error`, and doesn't run until it builds.

## Serving HTTP

An `http` function answers every method at `/functions/v1/<ref>/<slug>` and any sub-path below it.

```go
func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {
	var in struct {
		Email string `json:"email"`
	}
	if err := req.JSON(&in); err != nil {
		return nil, err
	}
	rows, err := ctx.DB.Insert("subscribers", map[string]any{"email": in.Email})
	if err != nil {
		return nil, tidepool.Reject(422, err.Error())
	}
	return tidepool.JSON(201, rows[0]), nil
}
```

```ts
const { data, error } = await tp.functions.invoke('subscribe', { body: { email: 'ada@example.com' } })
```

```bash
curl -X POST https://your-tidepool.example.com/functions/v1/<ref>/subscribe \
  -H "Authorization: Bearer tp_anon_..." \
  -H "Content-Type: application/json" \
  -d '{"email": "ada@example.com"}'
```

Non-public functions need a key or user token. HTTP calls time out after 10 seconds.

## Returning responses

| Return | Response |
| --- | --- |
| `tidepool.JSON(status, v)` | JSON with that status |
| `tidepool.Text(status, s)` | `text/plain` |
| `tidepool.Redirect(url)` | a redirect |
| `string` / `[]byte` | `text/plain` / `application/octet-stream` |
| `nil` | `204 No Content` |
| any other value | JSON, `200` |
| `tidepool.Reject(status, msg)` | that status with `{"error": {"code", "message"}}` |
| another error or a panic | `500` |
| a timeout | `504` |

## Validating writes with hooks

A `before_*` hook runs inside the write's transaction, once per row. Return an error to reject the write; nothing is stored.

```go
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	post, err := ctx.DB.First("SELECT public FROM posts WHERE id = ?", w.New["post_id"])
	if err != nil {
		return err
	}
	if post == nil || post["public"] != int64(1) {
		return tidepool.Reject(422, "comments can only be added to public posts")
	}
	return nil
}
```

Attach it with `{"table": "comments", "event": "before_insert"}`. The client gets `422` with your message.

## Changing values before they are written

Edit `w.New` in a before hook to change what gets stored.

```go
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	if body, ok := w.New["body"].(string); ok {
		w.New["body"] = strings.TrimSpace(body)
	}
	if ctx.User.Role == "authenticated" {
		w.New["author_id"] = ctx.User.ID
	}
	return nil
}
```

## Setting read-only fields in a hook

Clients can't write a [read-only column](/docs/rest#column-access-hidden-and-read-only-fields), but a before hook can. This one derives a `slug` from the title on every insert.

```go
package main

import (
	"regexp"
	"strings"

	"tidepool"
)

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	title, _ := w.New["title"].(string)
	slug := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if slug == "" {
		return tidepool.Reject(422, "posts need a title")
	}
	w.New["slug"] = slug
	return nil
}
```

Attach it with `{"table": "posts", "event": "before_insert"}` and mark `slug` read-only. Hooks also see hidden columns in `w.New` and `w.Old`.

## Reacting after a write

`after_*` hooks run in the same transaction, right after the row is written, so `w.New` has its id. Writes they make commit or roll back with the original write. `on_*` hooks run after the commit, asynchronously, for emails and HTTP calls.

```go
// on_insert on orders: tell Slack, after the order is safely stored.
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	_, err := ctx.Fetch("POST", ctx.Env("SLACK_WEBHOOK_URL"),
		map[string]any{"text": "New order #" + fmt.Sprint(w.New["id"])}, nil)
	return err
}
```

An `on_*` hook that writes to the table it watches triggers itself again, so guard against loops. See [Table hooks](/docs/hooks) for the full lifecycle and a webshop example.

## Hook events

| Event | Runs | Can reject |
| --- | --- | --- |
| `before_select` | before every client read (anon key and end users), see [scoping reads](/docs/hooks#scoping-reads) | yes, denies the read |
| `before_insert`, `before_update`, `before_delete` | in the transaction, before the row is written | yes |
| `after_insert`, `after_update`, `after_delete` | in the same transaction, after the row is written | yes, rolls everything back |
| `on_insert`, `on_update`, `on_delete` | after commit, asynchronously, best-effort | no |

Hooks run for writes through REST, MCP, the dashboard and `ctx.DB.Insert/Update/Delete`. Raw SQL doesn't run hooks. `table` may be `"*"`. Hooks time out after 2 seconds, and a `before_*` or `after_*` hook that times out rejects the write.

## Background jobs

Slow or flaky work (emails, embeddings, third-party APIs) doesn't belong in a request or a write. Queue it as a job instead, and the function's `Job` runs it in the background with retries.

```go
// after_insert on documents: embed the text once the row is safely stored.
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	return ctx.Queue("embed", map[string]any{"id": w.New["id"]})
}
```

```go
// The embed function.
func Job(ctx *tidepool.Context, job *tidepool.Job) error {
	var input struct {
		ID int64 `json:"id"`
	}
	if err := job.JSON(&input); err != nil {
		return err
	}
	doc, err := ctx.DB.First("SELECT body FROM documents WHERE id = ?", input.ID)
	if err != nil || doc == nil {
		return err
	}
	res, err := ctx.Fetch("POST", "https://api.example.com/embed", map[string]any{"input": doc["body"]},
		map[string]string{"Authorization": "Bearer " + ctx.Env("EMBED_API_KEY")})
	if err != nil {
		return err
	}
	if !res.OK() {
		return fmt.Errorf("embedding API answered %d", res.Status)
	}
	var out struct {
		Vector []float64 `json:"vector"`
	}
	if err := res.JSON(&out); err != nil {
		return err
	}
	_, err = ctx.DB.Update("documents", tidepool.Where{"id": input.ID}, map[string]any{"embedding": out.Vector})
	return err
}
```

- `ctx.Queue(function, payload)` queues a job for the `Job` of any function in the project; `ctx.QueueIn(delay, function, payload)` runs it no earlier than `delay` from now. The payload is sent as JSON (at most 64 KiB) and read back with `job.JSON(&v)`.
- Queued from a `before_*` or `after_*` hook, the job only exists if the write commits: a rejected or rolled-back write queues nothing.
- Jobs start within a second. A job that returns an error or runs longer than 30 seconds is retried after 10s, then 40s (10s × attempt²), for 3 attempts in all. After the third attempt it stays in the queue as `failed`, so you can read its error and retry it. Successful jobs are removed.
- Every run is logged like any other invocation, with trigger `job` (or `cron`).
- A project holds at most 10,000 pending jobs.

You can also queue a job from outside, for example a backfill:

```bash
curl -X POST https://your-tidepool.example.com/api/v1/projects/<ref>/functions/embed/jobs \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{"payload": {"id": 42}, "delay_seconds": 0}'
```

`GET …/jobs?status=failed` lists failed jobs with their `last_error`; `POST …/jobs/<id>/retry` runs one again and `DELETE …/jobs/<id>` drops it. The function editor's **Jobs** tab shows the queue too.

## Schedules

Give a function `schedules` to run its `Job` on a timer. Each is a cron expression in UTC:

```bash
curl -X PATCH https://your-tidepool.example.com/api/v1/projects/<ref>/functions/cleanup \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{"schedules": ["*/15 * * * *", "0 3 * * mon-fri"]}'
```

| Field | Values |
| --- | --- |
| minute | 0-59 |
| hour | 0-23 (UTC) |
| day of month | 1-31 |
| month | 1-12 or `jan`-`dec` |
| day of week | 0-7 (0 and 7 are Sunday) or `sun`-`sat` |

Fields take `*`, lists (`1,15`), ranges (`9-17`) and steps (`*/5`, `0-30/10`). When both day fields are restricted, either one matching is enough, as in standard cron. The macros `@hourly`, `@daily`, `@weekly`, `@monthly` and `@yearly` (or `@annually`) work too. A function has at most 10 schedules.

Each firing queues a job, so schedules get the same retries and logs as `ctx.Queue`. In `Job`, `job.Schedule` is the expression that fired and the payload is `null`:

```go
func Job(ctx *tidepool.Context, job *tidepool.Job) error {
	if job.Schedule != "" {
		_, err := ctx.DB.Exec("DELETE FROM sessions WHERE expires_at < datetime('now')")
		return err
	}
	return nil
}
```

A disabled function's schedules don't fire, and if the server was down, firings from the last few minutes are caught up when it comes back; older ones are skipped. `GET …/schedules` lists every schedule with its `next_run`.

## Environment variables

Store API keys for third-party services (an AI provider, email, payments) as project environment variables, also called secrets, and read them with `ctx.Env`. Add them under **Settings → Environment variables** (or on the Functions page), with the `set_secret` MCP tool, or through the API. Values are write-only: the API only lists names.

```bash
curl -X PUT https://your-tidepool.example.com/api/v1/projects/<ref>/secrets/OPENAI_API_KEY \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{"value": "sk-..."}'
```

```go
key := ctx.Env("OPENAI_API_KEY") // "" when unset
```

## Calling other services

`ctx.Fetch` makes outbound HTTP calls with a timeout. The body may be nil, a string, `[]byte` or any value sent as JSON.

```go
res, err := ctx.Fetch("POST", "https://api.example.com/welcome",
	map[string]any{"to": email},
	map[string]string{"Authorization": "Bearer " + ctx.Env("MAIL_API_KEY")})
if err != nil || !res.OK() {
	ctx.Log("welcome mail failed", err)
}
```

## Testing a function

A function can carry its own tests: a second Go file with `func TestName(t *tidepool.T)` funcs. Write them on the **Tests** tab of the function editor, or send them as `tests` next to `source`. For the subscribe function above, with the [rules](/docs/rest#validation-rules) `required` and `email` on the column:

```go
package main

import "tidepool"

func TestSubscribe(t *tidepool.T) {
	res := t.Post("/", map[string]any{"email": "ada@example.com"})
	t.Equal(res.Status, 201)
	t.Equal(len(t.Rows("subscribers", nil)), 1)
}

func TestBadEmails(t *tidepool.T) {
	for _, email := range []string{"", "nope"} {
		t.Run("email "+email, func(t *tidepool.T) {
			t.Equal(t.Post("/", map[string]any{"email": email}).Status, 422)
		})
	}
}
```

- **Safe.** Every test gets its own empty copy of the project's database: your tables, rules and hooks, none of your rows. Secrets are unset (`t.Setenv`), `ctx.Fetch` only reaches what you fake (`t.FakeFetch`), and queued jobs are recorded (`t.Jobs()`) instead of run.
- **As any user.** `t.As(tidepool.User{ID: "u1"})` calls the function and reads and writes tables as that end user, `t.As(tidepool.User{})` as an anon key that may write, so you can test rules and read scopes.
- **Before every deploy.** Tests run when you save a change to the code, tests or hooks. When one fails, nothing is deployed and the live version stays. Choose **Deploy anyway** (`"skip_tests": true` in the API) to save it regardless. Functions without tests deploy as always.

Run them from the Tests tab (unsaved changes included), with **Run all tests** on the Functions page, or through the API:

```bash
curl -X POST https://your-tidepool.example.com/api/v1/projects/<ref>/tests \
  -H "Authorization: Bearer tp_sk_..."
```

It answers a report per function, with the line and message of every failed check. Agents use `run_tests`, and must send tests along with new code; see [MCP](/docs/mcp#tests). Everything `t` can do is in the [SDK reference](/docs/functions-sdk#testing).

## Trying a function

`invoke` runs a saved function once on the project's own data, like the **Try** tab in the editor. What a hook writes is rolled back; what `Handle` and `Job` write is kept.

```bash
curl -X POST https://your-tidepool.example.com/api/v1/projects/<ref>/functions/subscribe/invoke \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{"method": "POST", "path": "/", "body": {"email": "ada@example.com"}}'
```

An HTTP run returns `{status, headers, body, logs, error, duration_ms}`. To try a hook, send `{"event": "before_insert", "table": "comments", "new": {…}, "old": {…}}` and get back `{accepted, status, error, new, logs, duration_ms}`. To try a `Job`, send `{"job": <payload>}` (or `{"schedule": "*/5 * * * *"}` for a schedule firing) and get back `{ok, error, logs, duration_ms}`; it runs once, right away, without the queue or retries.

## Reading logs

Every invocation, real or test, is logged with its trigger, status and duration, plus your `ctx.Log` lines.

```bash
curl https://your-tidepool.example.com/api/v1/projects/<ref>/functions/subscribe/logs \
  -H "Authorization: Bearer tp_sk_..."
```

For the whole project at once, open the **Logs** page: every function call, job and schedule run, webhook delivery and failed client API request (REST, auth, storage and function calls that answered 400 or more), each marked OK or failed. The same list is at `GET /api/v1/projects/<ref>/logs?source=&level=&limit=&before=` (`source` is `api`, `function`, `job` or `webhook`; `level` is `ok` or `error`; `before` is the `id` of the last entry of the previous page) and in the MCP tool `get_project_logs`. The project overview sums up the last 24 hours.

## SDK reference

### tidepool.Context

| Member | |
| --- | --- |
| `ctx.DB` | the project database |
| `ctx.User` | the caller: `Role` (`service`, `anon`, `authenticated`), `ID`, `Email`, `Claims`. In hooks, the writer; in `users` hooks that is `auth` when Tidepool Auth writes a profile row (sign-up, OAuth profile fill, deleting a user). Read the caller's profile with `ctx.DB.First("SELECT * FROM users WHERE id = ?", ctx.User.ID)`. |
| `ctx.Project`, `ctx.Function` | the project ref and the function's slug |
| `ctx.Env(name)` | a project secret, or `""` |
| `ctx.Log(args...)`, `ctx.Logf(format, args...)` | write to the function's logs |
| `ctx.Fetch(method, url, body, headers)` | outbound HTTP; the response has `Status`, `Headers`, `Body`, `OK()`, `Text()`, `JSON(&v)` |
| `ctx.Queue(function, payload)`, `ctx.QueueIn(delay, function, payload)` | queue a job for a function's `Job` |

### tidepool.Request

`Method`, `Path` (after the slug, `"/"` by default), `Query`, `Headers` and `Body []byte`, plus `req.Header(name)`, `req.JSON(&v)` (rejects with 400 on bad JSON) and `req.Text()`.

### tidepool.Write

`Op` (`select`, `insert`, `update`, `delete`), `Table`, `New` (the values being written; only the changed columns on updates), `Old` (the current row on updates and deletes), `User` and `Source`.

In a `before_select` hook, `w.Where(column, value)`, `w.Filter(column, op, value)` and `w.Or(tidepool.Eq(...), tidepool.Eq(...))` limit the rows the client reads. Conditions: `tidepool.Eq`, `Neq`, `Gt`, `Gte`, `Lt`, `Lte`, `In(column, values...)` and `Is(column, nil|true|false)`.

Values in `New` arrive as the client sent them (`float64` numbers, `bool` booleans). Values read with `ctx.DB` are SQL values: `int64`, `float64`, `string`, `[]byte` or `nil`, with booleans as `int64` 0 or 1.

### tidepool.Job

`ID`, `Function`, `Schedule` (the cron expression that queued it, `""` for `ctx.Queue`), `Payload` (raw JSON, `null` for schedules), `Attempt` (from 1), `MaxAttempts` and `QueuedAt`, plus `job.JSON(&v)` to decode the payload.

### ctx.DB

```go
rows, err := ctx.DB.Query("SELECT id, title FROM posts WHERE public = ? LIMIT ?", 1, 10)
post, err := ctx.DB.First("SELECT * FROM posts WHERE id = ?", id) // nil when no row
n, err := ctx.DB.Exec("UPDATE posts SET views = views + 1 WHERE id = ?", id)

rows, err := ctx.DB.Select("posts", tidepool.Query{Where: tidepool.Where{"public": true}, Order: "created_at.desc", Limit: 20})
created, err := ctx.DB.Insert("posts", map[string]any{"title": "Hello"})
updated, err := ctx.DB.Update("posts", tidepool.Where{"id": 1}, map[string]any{"title": "Hi"})
deleted, err := ctx.DB.Delete("posts", tidepool.Where{"id": 1})
```

`Query`, `First` and `Exec` run raw SQL; inside a before hook they share the write's transaction. `Select`, `Insert`, `Update` and `Delete` go through the data plane (type conversion, hooks, realtime, webhooks) and aren't available inside before hooks. Functions act with the service role.

### Rejecting

`tidepool.Reject(status, message)` takes a status from 400 to 599 (422 by default). Any other error returned from a hook rejects with 422.

### Allowed imports

`tidepool` and these standard packages: bytes, cmp, crypto/aes, crypto/cipher, crypto/ed25519, crypto/hmac, crypto/md5, crypto/rand, crypto/sha1, crypto/sha256, crypto/sha512, crypto/subtle, encoding/base32, encoding/base64, encoding/binary, encoding/csv, encoding/hex, encoding/json, encoding/xml, errors, fmt, hash, hash/crc32, hash/fnv, html, io, maps, math, math/big, math/bits, math/rand, math/rand/v2, net/url, regexp, slices, sort, strconv, strings, time, unicode, unicode/utf16, unicode/utf8.

There is no `os`, `net`, `os/exec`, `syscall`, `reflect`, `unsafe` or `plugin`, and no `go` statements.

## Management API

| Request | |
| --- | --- |
| `GET /api/v1/projects/<ref>/functions` | list |
| `POST /api/v1/projects/<ref>/functions` | create |
| `GET`, `PATCH`, `DELETE …/functions/<slug>` | read, change, delete |
| `POST …/functions/<slug>/tests` | run its tests, on the unsaved changes in the body (`{}` for none) |
| `POST …/tests` | run the tests of every function |
| `POST …/functions/<slug>/invoke` | run it once |
| `GET …/functions/<slug>/logs` | latest logs, newest first |
| `POST …/functions/<slug>/jobs` | queue a job: `{payload, delay_seconds}` |
| `GET …/jobs?function=&status=&limit=` | pending, running and failed jobs, newest first |
| `POST …/jobs/<id>/retry`, `DELETE …/jobs/<id>` | retry or delete a job |
| `GET …/schedules` | every schedule with its function and `next_run` |
| `GET …/logs?source=&level=&limit=&before=` | the project's activity log, newest first |
| `GET …/secrets`, `PUT`/`DELETE …/secrets/<name>` | secrets |
