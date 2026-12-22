# Tidepool functions SDK

Functions are Go source files (`package main`) interpreted at runtime, so saving deploys them. A function can serve HTTP, run as hooks on row writes and client reads, run queued jobs and schedules, or any mix of these. Business rules live here: there is no RLS, keys only grant coarse scopes.

```go
package main

import "tidepool"

// HTTP: any method on /functions/v1/{ref}/{slug} (and /{slug}/sub/path).
func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {
	return map[string]any{"ok": true}, nil
}

// Hooks: runs for the {table, event} pairs in the function's hooks.
// w.Phase tells which phase it runs in when one function has several.
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	return nil
}

// Jobs: runs for jobs queued with ctx.Queue and for each firing of the
// function's schedules.
func Job(ctx *tidepool.Context, job *tidepool.Job) error {
	return nil
}
```

## Triggers

- **HTTP** (`http: true`): `Handle` answers every method. Non-public functions need a key (`Authorization: Bearer <key>` or `apikey`); public ones accept anonymous calls. Timeout: 10s.
- **Hooks**: `{table, event}` pairs (table `"*"` matches every table). Each event is a phase and an operation; timeout 2s per hook. Hooks run for writes through REST, MCP, the dashboard and `ctx.DB.Insert/Update/Delete`; raw SQL (`/sql`, `ctx.DB.Exec`) does not run hooks. `before_select` runs for client reads instead (see Read scope).

| Phase | Events | When | Can |
| --- | --- | --- | --- |
| **before** | `before_insert`, `before_update`, `before_delete` | in the write's transaction, before the row is written | validate, `Reject` (nothing is written), change `w.New` (fill or override columns, including read-only ones) |
| **after** | `after_insert`, `after_update`, `after_delete` | in the same transaction, right after the row is written; `w.New` is the stored row with its generated `id` and defaults, `w.Old` the previous row | write to other tables with `ctx.DB` (atomically: everything commits or rolls back together), `Reject` to roll back the whole write |
| **on** | `on_insert`, `on_update`, `on_delete` | after commit, asynchronously (within about a second), best effort | side effects outside the database: emails, `ctx.Fetch` to other APIs. Cannot reject; an error is only logged |
| **read** | `before_select` | before every read by a client (the anon key or an end user), never for the service role, MCP, the dashboard or functions | limit the rows with `w.Where`, `w.Filter` and `w.Or` (see Read scope); `Reject` denies the read |

- **Storage hooks**: `{table: "storage.<bucket>", event}` (or `"storage.*"` for every bucket; a plain `"*"` never matches storage). They run for uploads and deletes through the storage API, MCP and the dashboard. `w.Table` is `"storage.<bucket>"` and the file is a map of `bucket`, `name` (its path), `size` (`int64` bytes) and `content_type`.

| Event | When | Can |
| --- | --- | --- |
| `before_upload` | once the file is received, before it is stored or replaces anything; the file is in `w.New`, `w.Op` is `upload` | `Reject` refuses the upload (the client gets your status and message); `w.User` is the uploader |
| `on_upload` | after the file is stored, asynchronously; the file is in `w.New` | side effects (thumbnails, emails, recording it with `ctx.DB`). Cannot reject |
| `on_delete` | after a file is deleted, asynchronously; the file is in `w.Old` | clean-up. Cannot reject |

- **Jobs and schedules**: `Job` runs queued work (see Jobs and schedules); timeout 30s per attempt.

Writes a hook makes with `ctx.DB.Insert/Update/Delete` run that table's own hooks too, in the same transaction, and are published (realtime, webhooks, on hooks) only after the outer write commits. Nesting stops at 8 levels with a 422 (`hooks nested writes more than 8 levels deep`), which usually means a hook triggers itself.

## Read scope

Hooks only run on writes, so without a read scope any client can read every row. A `before_select` hook scopes the reads of clients (the anon key and end users); trusted callers (the service role, MCP with a service key, the dashboard, functions) are never scoped. Its `w.Op` is `"select"`, `w.Phase` `"before"`, and `w.New`/`w.Old` are nil.

| Call | Limits the read to rows where |
| --- | --- |
| `w.Where(column, value)` | column equals value (`nil` matches NULL) |
| `w.Filter(column, op, value)` | column op value, op one of `eq`, `neq`, `gt`, `gte`, `lt`, `lte`, `in` (value a slice), `is` (`nil`, `true` or `false`) |
| `w.Or(cond, cond, ...)` | at least one condition holds; conditions are `tidepool.Eq`, `Neq`, `Gt`, `Gte`, `Lt`, `Lte`, `In(column, values...)` and `Is(column, nil/true/false)` |

Every call adds a condition that must hold, ANDed with the client's own filters. They apply to REST selects (counts, ordering, paging and `nearest` included), to the rows a client's update or delete can touch (rows outside the scope are left alone: 0 rows), and to realtime (changes of rows outside the scope are not delivered). Conditions are plain column comparisons, not SQL, and may use hidden columns. `tidepool.Reject(status, message)` denies the read with that status; any other error, an invalid column or operator, or a timeout denies it too. Read hooks are only logged when they fail or call `ctx.Log`.

Example: posts are visible if public or yours. Attach to `{table: "posts", event: "before_select"}`:

```go
package main

import "tidepool"

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	if ctx.User.ID == "" {
		w.Where("public", true) // the anon key: public posts only
		return nil
	}
	w.Or(tidepool.Eq("public", true), tidepool.Eq("user_id", ctx.User.ID))
	return nil
}
```

A client asking for `GET /rest/v1/{ref}/posts?order=created_at.desc` then gets the public posts and their own drafts; `?public=eq.false` gives only their own drafts.

For the common "only your own rows" there is no code to write: mark the column holding the user's id as the table's **owner** (`owner: true`, text or uuid, one per table). A client insert sets it to the end user's id, clients can't set or change it, and their reads, updates, deletes and realtime changes are limited to their own rows; the anon key sees nothing and gets 401 on writes. An owner column and `before_select` hooks stack.

## Handle's return value

| Return | Response |
| --- | --- |
| `*tidepool.Response` | its `Status`, `Headers` and `Body` (encoded like below); `Set-Cookie` and `Clear-Site-Data` are dropped, as functions are served from the dashboard's origin |
| `string` | `text/plain` |
| `[]byte` | `application/octet-stream` |
| `nil` | `204 No Content` |
| anything else | JSON, status 200 |
| an error from `tidepool.Reject(status, msg)` | that status, `{"error": {"code", "message"}}` |
| any other error, a panic | 500 with the message |
| timeout | 504 |
| stopped because the server ran low on memory | 503 |

Helpers: `tidepool.JSON(status, body)`, `tidepool.Text(status, text)`, `tidepool.Redirect(url)`.

## tidepool.Context

| Member | |
| --- | --- |
| `ctx.DB` | the project database (below) |
| `ctx.User` | the caller: `Role` (`service`, `anon` or `authenticated`), `ID` and `Email` of the end user, `Claims` of their JWT. For hooks, the writer: in hooks on the `users` table it is `auth` (with `ID` the user's id) when Tidepool Auth writes the profile row on sign-up, OAuth sign-in or user deletion. The caller's profile is their `users` row: `ctx.DB.First("SELECT * FROM users WHERE id = ?", ctx.User.ID)`. |
| `ctx.Project`, `ctx.Function` | the project ref and the function's slug |
| `ctx.Env(name) string` | a project secret (`""` when unset). Set secrets in the dashboard, the API (`PUT /api/v1/projects/{ref}/secrets/{name}`) or MCP (`set_secret`). |
| `ctx.Log(args...)`, `ctx.Logf(format, args...)` | write to the function's logs (the first 100 lines and 16 KiB of each run are kept, each line cut at 2 KiB; later lines are dropped) |
| `ctx.Fetch(method, url, body, headers) (*tidepool.FetchResponse, error)` | outbound HTTP. `body` is nil, a string, `[]byte`, or any value sent as JSON. The response has `Status`, `Headers`, `Body []byte`, `OK()`, `Text()` and `JSON(&v)`. |

## tidepool.Request

`Method`, `Path` (after the slug, `"/"` by default), `Query map[string]string`, `Headers map[string]string`, `Body []byte`, plus `req.Header(name)`, `req.JSON(&v)` (rejects with 400 on bad JSON) and `req.Text()`.

## tidepool.Write

`Phase` (`before`, `after`, `on`), `Op` (`select`, `insert`, `update`, `delete`, or `upload` for storage hooks), `Table`, `New map[string]any`, `Old map[string]any`, `User` and `Source` (`rest`, `mcp`, `dashboard`, `function`, `realtime`, ...). In `before_select` hooks, `Where`, `Filter` and `Or` scope the read (see Read scope).

- before: `New` holds the values being written (only the changed columns for updates, nil for deletes) and may be changed; `Old` is the current row for updates and deletes.
- after and on: `New` is the stored row (nil for deletes) and `Old` the previous row. Changing `New` has no effect.

In before hooks, values in `New` arrive as the client sent them: JSON numbers are `float64`, booleans `bool`. In after and on hooks they are stored values: integers `int64`, reals `float64`, booleans `bool`. Values read with `ctx.DB` are SQL values: integers `int64`, reals `float64`, text `string`, blobs `[]byte`, NULL `nil` (booleans are stored as `int64` 0/1).

## ctx.DB

```go
rows, err := ctx.DB.Query("SELECT id, title FROM posts WHERE public = ? LIMIT ?", 1, 10) // []map[string]any
post, err := ctx.DB.First("SELECT * FROM posts WHERE id = ?", id)                       // nil when no row
n, err := ctx.DB.Exec("UPDATE posts SET views = views + 1 WHERE id = ?", id)            // rows changed

rows, err := ctx.DB.Select("posts", tidepool.Query{Where: tidepool.Where{"public": true}, Order: "created_at.desc", Limit: 20})
created, err := ctx.DB.Insert("posts", map[string]any{"title": "Hello"})
updated, err := ctx.DB.Update("posts", tidepool.Where{"id": 1}, map[string]any{"title": "Hi"})
deleted, err := ctx.DB.Delete("posts", tidepool.Where{"id": 1})
```

- `Query`, `First` and `Exec` run raw SQL with `?` placeholders. `Select`, `Insert`, `Update` and `Delete` use the data plane: column types are converted (JSON, booleans, vectors) and the table's hooks run. `Where` matches equal values (`nil` matches NULL); use `Query` for anything more complex.
- Inside before and after hooks, all of them run in the write's transaction: they see the rows written so far and commit or roll back with the write. In HTTP functions and on hooks, each data-plane call is its own transaction.
- Functions act with the service role: they can read and write every table.

## Jobs and schedules

`Job` runs work in the background, with retries: slow or flaky calls (emails, embeddings, other APIs) that shouldn't hold up a request or a write.

```go
// In a hook or Handle: queue work for a function's Job (here this one).
err := ctx.Queue(ctx.Function, map[string]any{"order": w.New["id"]})
err = ctx.QueueIn(10*time.Minute, "reminders", map[string]any{"user": ctx.User.ID})

func Job(ctx *tidepool.Context, job *tidepool.Job) error {
	var in struct {
		Order int64 `json:"order"`
	}
	if err := job.JSON(&in); err != nil {
		return err
	}
	// ... returning an error retries the job
	return nil
}
```

- `ctx.Queue(function, payload)` and `ctx.QueueIn(delay, function, payload)` queue a job for the `Job` of `function`, a slug in this project (`ctx.Function` for this one). The function must exist and have a `Job`. The payload is encoded as JSON (at most 64 KiB; queue an id rather than a large row). The delay is at most a year.
- Queued from a before or after hook, the job only exists if the write commits: a `Reject`, a failed write and hook tests queue nothing. Elsewhere (Handle, on hooks, Job) it is queued right away.
- `tidepool.Job` has `ID`, `Function`, `Schedule` (the cron expression that queued it, `""` for `ctx.Queue`), `Payload` (`json.RawMessage`, `null` for schedules), `Attempt` (1-based), `MaxAttempts` and `QueuedAt`; `job.JSON(&v)` decodes the payload.
- **Retries.** A job gets 3 attempts. An error (or a panic or timeout) retries it after 10s × attempt² (10s, then 40s); after the last attempt it is kept as `failed` (the newest 100 per project), where it can be retried or deleted. A disabled function's jobs fail the same way. Successful jobs are removed. A job may run more than once (after a crash, or a retry after partial work), so make it idempotent.
- **Schedules.** A function's `schedules` are up to 10 cron expressions in UTC. Each firing queues a job for its `Job` (with `job.Schedule` set and a null payload), so schedules get the same retries and logs. A function with schedules needs a `Job` (a build error otherwise).
- **Cron syntax.** Five fields: minute (0-59), hour (0-23), day of month (1-31), month (1-12 or `jan`-`dec`), day of week (0-7, 0 and 7 are Sunday, or `sun`-`sat`). Each field takes `*`, a value, a range `1-5`, a list `1,15`, and steps `*/15` or `0-30/10`. When both day fields are restricted, a day matches either (`0 9 1 * mon` runs on the 1st and every Monday). Macros: `@hourly`, `@daily` (or `@midnight`), `@weekly` (Sunday), `@monthly`, `@yearly` (or `@annually`). Examples: `*/5 * * * *` every 5 minutes, `0 9 * * mon-fri` 09:00 UTC on weekdays, `30 2 1 * *` 02:30 on the 1st of each month.
- **Limits.** 10,000 pending jobs per project, and 1,000 queued by the hooks of one write. Jobs run on up to 8 workers per server (at most 4 for one project), so a job may start a little after its time.
- Every run is recorded in the function's logs with trigger `job` (queued) or `cron` (a schedule): `job #12 ok`, `job #12 attempt 1/3, retrying in 10s: ...` or `job #12 failed permanently after 3 attempts: ...`.
- The API lists and manages them: `GET /api/v1/projects/{ref}/jobs?function=&status=` (`pending`, `running`, `failed`), `POST .../functions/{slug}/jobs` (`{"payload": ..., "delay_seconds": 0}`), `POST .../jobs/{id}/retry`, `DELETE .../jobs/{id}` and `GET .../schedules` (with each schedule's next run). MCP: `queue_job`, `list_jobs`, `retry_job`, `delete_job`, `list_schedules`.

## Security helpers

```go
sealed, err := ctx.Encrypt(apiToken)    // "v1.…": store it in a text column
plain, err := ctx.Decrypt(row["token"])  // fails if the value was changed

hash, err := tidepool.HashPassword(pw)    // bcrypt
ok := tidepool.CheckPassword(hash, pw)

tidepool.Hash(data)           // hex SHA-256
tidepool.HMAC(secret, body)   // hex HMAC-SHA256, e.g. to check a webhook signature
tidepool.Equal(a, b)          // constant-time comparison of secrets
tidepool.RandomToken(32)      // 32 random bytes as base64url (43 characters)
tidepool.UUID()               // random UUID v4
```

- `ctx.Encrypt` seals text with AES-256-GCM under a key of this project's own (derived from the server's key and the project ref), so no other project can open it; each call gives a different value. `ctx.Decrypt` fails with a clear error when the value was tampered with, cut short, or encrypted by another project. Use it for third-party tokens and other secrets your app stores per row; use project secrets (`ctx.Env`) for your own keys.
- `HashPassword` costs about 50-100ms by design; a hook has 2s.
- To verify a signature, compare with `tidepool.Equal(tidepool.HMAC(ctx.Env("SIGNING_SECRET"), req.Text()), sig)`, never with `==`.

## Rejecting

```go
return tidepool.Reject(403, "only the author can edit a post")
```

`Reject(status, message)` returns an error with an HTTP status (400-599, default 422). In a hook it rejects the write and the client receives that status and message. Returning any other error from a hook rejects with 422.

## Imports

`tidepool` plus these standard packages: bytes, cmp, crypto/aes, crypto/cipher, crypto/ed25519, crypto/hmac, crypto/md5, crypto/rand, crypto/sha1, crypto/sha256, crypto/sha512, crypto/subtle, encoding/base32, encoding/base64, encoding/binary, encoding/csv, encoding/hex, encoding/json, encoding/xml, errors, fmt, hash, hash/crc32, hash/fnv, html, io, maps, math, math/big, math/bits, math/rand, math/rand/v2, net/url, regexp, slices, sort, strconv, strings, time, unicode, unicode/utf16, unicode/utf8. No `os`, `net`, `reflect`, `unsafe` and so on, no `go` statements, and `time.AfterFunc` panics, since its func would run after the call. Use `ctx.Fetch` for HTTP and `ctx.Log` for output.

## Limits

- **Time.** HTTP functions get 10s, hooks 2s, job attempts 30s (also for loading the function and its package-level variables). At the deadline the function stops wherever it is: loops, `time.Sleep`, channel waits and `ctx.DB`/`ctx.Fetch` calls all end, and the caller gets a 504 (a hook rejects its write).
- **Memory per allocation.** One `make`, `strings.Repeat`, `bytes.Repeat`, `strings.Replace`/`ReplaceAll` (and the `bytes` versions), `Grow` (of a `strings.Builder` or `bytes.Buffer`) or array may take at most 64 MiB; call `Grow` directly, as `b.Grow(n)`. A bigger one panics with a message such as `make of 1099511627776 elements (1 bytes each) is over the 64 MiB limit per allocation`, which ends the call as an error (500), not the server. Arrays longer than that are a build error.
- **Call depth.** A func that calls itself without end, or thousands of levels deep, panics with `stack overflow`. Printing (`fmt`, `ctx.Log`) or `xml.Marshal`ing a value that holds itself panics too; `xml.NewEncoder` always does, so use `xml.Marshal`.
- **Memory overall.** When the server's heap passes 80% of its memory limit (GOMEMLIMIT), every running function is stopped with a 503 (`out_of_memory`). Slices and maps that grow in a loop count too, so page through data with `ctx.DB.Select` and `Limit` instead of loading everything.
- A panic, including one from these limits, becomes the function's error; it never takes the server down.

## Column flags and rules

Columns may be `read_only` (clients can't set them; hooks can, since the client's payload is checked before the before hooks run), `hidden` (clients never see them; hooks, functions and webhooks do), `owner` (see Read scope) and carry Laravel-style validation rules such as `required`, `max:120` or `exists:users,id`. Rules are checked on every insert and update after the before hooks, so a hook can fill a `required` read-only field, and `ctx.DB.Insert`/`Update` are validated too (raw SQL is not).

## Example: a webshop

Tables: `products(id, name, price real, stock integer)` and `orders(id, product_id, quantity, unit_price real read_only, total real read_only, status text read_only)`, plus `audit(action)`. Read-only columns can't be set by clients (anon key, end users); hooks set them. One function attached to `{orders, before_insert}` and `{orders, after_insert}` prices the order and takes the stock atomically:

```go
package main

import (
	"fmt"

	"tidepool"
)

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	if w.Phase == "after" {
		return reserve(ctx, w)
	}

	// before_insert: validate and enrich the order from the current product.
	qty := number(w.New["quantity"])
	if qty < 1 {
		return tidepool.Reject(422, "quantity must be at least 1")
	}
	product, err := ctx.DB.First("SELECT name, price, stock FROM products WHERE id = ?", w.New["product_id"])
	if err != nil {
		return err
	}
	if product == nil {
		return tidepool.Reject(422, "unknown product")
	}
	if number(product["stock"]) < qty {
		return tidepool.Reject(422, fmt.Sprintf("only %v of %v left", product["stock"], product["name"]))
	}
	w.New["unit_price"] = product["price"]
	w.New["total"] = number(product["price"]) * qty
	w.New["status"] = "placed"
	return nil
}

// after_insert: the order is stored (w.New["id"] is set); take the stock and
// audit it in the same transaction. A Reject here rolls the order back too.
func reserve(ctx *tidepool.Context, w *tidepool.Write) error {
	qty := number(w.New["quantity"])
	product, err := ctx.DB.First("SELECT stock FROM products WHERE id = ?", w.New["product_id"])
	if err != nil {
		return err
	}
	if _, err := ctx.DB.Update("products", tidepool.Where{"id": w.New["product_id"]}, map[string]any{"stock": number(product["stock"]) - qty}); err != nil {
		return err
	}
	_, err = ctx.DB.Insert("audit", map[string]any{"action": fmt.Sprintf("order %v reserved %v", w.New["id"], qty)})
	return err
}

func number(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int64:
		return float64(n)
	}
	return 0
}
```

A second function on `{orders, after_insert}` queues the receipt in the order's transaction, so it is only sent if the order commits, and its `Job` retries the mail API when it fails:

```go
package main

import "tidepool"

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	return ctx.Queue(ctx.Function, map[string]any{"order": w.New["id"], "total": w.New["total"]})
}

func Job(ctx *tidepool.Context, job *tidepool.Job) error {
	var order map[string]any
	if err := job.JSON(&order); err != nil {
		return err
	}
	res, err := ctx.Fetch("POST", "https://api.mailer.example/send", map[string]any{
		"template": "receipt", "order": order["order"], "total": order["total"],
	}, map[string]string{"Authorization": "Bearer " + ctx.Env("MAILER_KEY")})
	if err != nil {
		return err
	}
	if !res.OK() {
		return tidepool.Reject(res.Status, "mailer answered "+res.Text())
	}
	return nil
}
```

A client then just inserts `{"product_id": 1, "quantity": 2}` with its key or JWT and gets back the priced order; an order for more than the stock fails with 422 and changes nothing.

## Example: comment rules

Attach to `{table: "comments", event: "before_insert"}`:

```go
package main

import (
	"strings"

	"tidepool"
)

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	if ctx.User.Role == "anon" {
		return tidepool.Reject(401, "sign in to comment")
	}
	post, err := ctx.DB.First("SELECT public FROM posts WHERE id = ?", w.New["post_id"])
	if err != nil {
		return err
	}
	if post == nil || post["public"] != int64(1) {
		return tidepool.Reject(422, "comments can only be added to public posts")
	}
	body, _ := w.New["body"].(string)
	if strings.TrimSpace(body) == "" {
		return tidepool.Reject(422, "a comment needs a body")
	}
	w.New["body"] = strings.TrimSpace(body)
	if ctx.User.ID != "" {
		w.New["author_id"] = ctx.User.ID
	}
	return nil
}
```

## Example: an HTTP endpoint

```go
package main

import "tidepool"

func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {
	if req.Method != "POST" {
		return tidepool.JSON(405, map[string]string{"error": "use POST"}), nil
	}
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
	res, err := ctx.Fetch("POST", "https://api.example.com/welcome", map[string]any{"to": in.Email},
		map[string]string{"Authorization": "Bearer " + ctx.Env("MAIL_API_KEY")})
	if err != nil || !res.OK() {
		ctx.Log("welcome mail failed", err)
	}
	return tidepool.JSON(201, rows[0]), nil
}
```

## Testing

A function can have tests: a second Go file (`tests`, next to `source`) with `func TestName(t *tidepool.T)` funcs. They run before a save that changes the code, tests or hooks. When one fails nothing is deployed and the live version stays, unless the save has `skip_tests: true`. Over MCP, new source needs tests; elsewhere they are optional.

```go
package main

import "tidepool"

// Tests for the webshop hook above, on orders.
func TestOrderTakesStock(t *tidepool.T) {
	t.Seed("products", map[string]any{"name": "Mug", "price": 12.5, "stock": 3})
	user := t.As(tidepool.User{ID: "u1", Email: "ada@example.com"})

	res := user.Insert("orders", map[string]any{"product_id": 1, "quantity": 2})
	t.Equal(res.Status, 201)
	t.Equal(res.Rows[0]["total"], 25)
	t.Equal(t.Rows("products", nil)[0]["stock"], 1)
}

func TestOrderIsRejected(t *tidepool.T) {
	t.Seed("products", map[string]any{"name": "Mug", "price": 12.5, "stock": 3})
	for name, quantity := range map[string]int{"none": 0, "more than in stock": 4} {
		t.Run(name, func(t *tidepool.T) {
			res := t.Insert("orders", map[string]any{"product_id": 1, "quantity": quantity})
			t.Equal(res.Status, 422)
		})
	}
	t.Equal(len(t.Rows("orders", nil)), 0)
}
```

Every test gets its own empty copy of the project's database: the same tables, rules, indexes and triggers, no rows. Seed what a test needs; ids start at 1. `t.Run` cases share their test's database. All of the project's functions are there, so other hooks on the tables run too. Tests can call the unexported funcs of the function's source, but run in an instance of their own: setting one of its package variables doesn't change what `t.Get` or a hook sees.

| Call | |
| --- | --- |
| `t.Get(path)`, `t.Post(path, body)`, `t.Call(method, path, body, headers)` | call `Handle`; `path` starts after the slug and may have a query string. Returns a `*tidepool.TestResult` |
| `t.Insert(table, rows...)`, `t.Update(table, where, values)`, `t.Delete(table, where)`, `t.Select(table, query)` | use a table like an app does over REST: rules, hooks and read scopes apply. Returns a `*tidepool.TestResult` |
| `t.Upload(bucket, name, contentType, size)` | run the storage hooks of an upload. No file is stored, and the bucket's size, type and access rules aren't checked |
| `t.As(tidepool.User{ID: "u1"})` | a client with all calls above, acting as that end user; `tidepool.User{}` is the anon key, with `data:write` (the default anon key can only read). `t` itself is the service role |
| `t.Job(payload)`, `t.Schedule("@daily")` | run `Job` once; returns its error |
| `t.Seed(table, rows...)`, `t.Rows(table, where)` | insert rows (hooks run) and read them back, as `[]map[string]any`; an error ends the test. `where` is a `tidepool.Where`, or `nil` for every row |
| `t.DB` | the database, as `ctx.DB` |
| `t.Jobs()` | the jobs queued with `ctx.Queue`, as `[]*tidepool.Job`. They are recorded, not run |
| `t.FakeFetch(url, res)` | answer `ctx.Fetch` calls to URLs that start with `url`, e.g. with `tidepool.JSON(200, map[string]any{"id": "x"})`. Without a fake they fail |
| `t.Fetched()` | the `ctx.Fetch` calls made: `Method`, `URL`, `Headers`, `Body`, `JSON(&v)`, `Text()` |
| `t.Setenv(name, value)` | set a secret; the project's real ones are never visible to tests |
| `t.Equal(got, want)` | fail unless both are the same JSON, so `1`, `int64(1)` and `1.0` are equal |
| `t.Error(...)`, `t.Errorf`, `t.Fatal(...)`, `t.Fatalf` | fail; `Fatal` also ends the test |
| `t.Log(...)`, `t.Logf` | add a line to the output, which also has the `ctx.Log` lines and errors of the functions that ran |
| `t.Run(name, func(t *tidepool.T) {...})` | a case with its own result |

A `TestResult` has `Status` (as REST answers: 201 for an insert, 422 for a rejected write), `Error` (the message), `Rows` (of a table call), `Body` (the decoded JSON or text of `Handle`), `Headers`, `JSON(&v)` and `Text()`.

`on_*` hooks have run by the time a call returns. A test may take 10 seconds and its database 64 MiB; a run may take 45 seconds, and a project has one run at a time.

`POST /api/v1/projects/{ref}/tests` (MCP: `run_tests`) runs the tests of every function; `POST .../functions/{slug}/tests` runs one function's, with `{}` or with unsaved changes such as `{"source": "...", "tests": "..."}`. Reports look like `{function, ok, passed, failed, error, tests: [{name, ok, failures: [{line, message}], logs, duration_ms}]}`; `error` is set when the code does not build. A save with failing tests answers 422 `tests_failed` with the report in `error.report`.

## Trying a function

`POST /api/v1/projects/{ref}/functions/{slug}/invoke` (MCP: `invoke_function`) runs a saved function once on the project's own data:

- HTTP: `{"method": "POST", "path": "/", "query": {}, "headers": {}, "body": {...}}` returns `{status, headers, body, logs, error, duration_ms}`.
- Hook: `{"event": "before_insert", "table": "comments", "new": {...}, "old": {...}}` (any phase) returns `{accepted, status, error, new, logs, duration_ms}`. Everything the hook writes is rolled back. A `before_select` run also returns `scope`, the conditions it set (`[[{column, op, value}, ...], ...]`: every group must hold, any condition within one); pass `"user": {"role": "authenticated", "id": "..."}` to run it as a client.

- Job: `{"job": {...}}` runs `Job` once with that payload, or `{"schedule": "@daily"}` as if that schedule fired; it returns `{ok, error, logs, duration_ms}`. Nothing is queued or retried, and its writes are kept.

Every invocation is recorded in the function's logs (`GET .../functions/{slug}/logs`, MCP `get_function_logs`).
