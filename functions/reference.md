# Tidepool functions SDK

Functions are Go source files (`package main`) interpreted at runtime, so saving deploys them. A function can serve HTTP, run as hooks on row writes and client reads, or both. Business rules live here: there is no RLS, keys only grant coarse scopes.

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
| `*tidepool.Response` | its `Status`, `Headers` and `Body` (encoded like below) |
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
| `ctx.User` | the caller: `Role` (`service`, `anon` or `authenticated`), `ID` and `Email` of the end user, `Claims` of their JWT. For hooks, the writer. |
| `ctx.Project`, `ctx.Function` | the project ref and the function's slug |
| `ctx.Env(name) string` | a project secret (`""` when unset). Set secrets in the dashboard, the API (`PUT /api/v1/projects/{ref}/secrets/{name}`) or MCP (`set_secret`). |
| `ctx.Log(args...)`, `ctx.Logf(format, args...)` | write to the function's logs (100 lines per call) |
| `ctx.Fetch(method, url, body, headers) (*tidepool.FetchResponse, error)` | outbound HTTP. `body` is nil, a string, `[]byte`, or any value sent as JSON. The response has `Status`, `Headers`, `Body []byte`, `OK()`, `Text()` and `JSON(&v)`. |

## tidepool.Request

`Method`, `Path` (after the slug, `"/"` by default), `Query map[string]string`, `Headers map[string]string`, `Body []byte`, plus `req.Header(name)`, `req.JSON(&v)` (rejects with 400 on bad JSON) and `req.Text()`.

## tidepool.Write

`Phase` (`before`, `after`, `on`), `Op` (`select`, `insert`, `update`, `delete`), `Table`, `New map[string]any`, `Old map[string]any`, `User` and `Source` (`rest`, `mcp`, `dashboard`, `function`, `realtime`, ...). In `before_select` hooks, `Where`, `Filter` and `Or` scope the read (see Read scope).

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

## Rejecting

```go
return tidepool.Reject(403, "only the author can edit a post")
```

`Reject(status, message)` returns an error with an HTTP status (400-599, default 422). In a hook it rejects the write and the client receives that status and message. Returning any other error from a hook rejects with 422.

## Imports

`tidepool` plus these standard packages: bytes, cmp, crypto/aes, crypto/cipher, crypto/ed25519, crypto/hmac, crypto/md5, crypto/rand, crypto/sha1, crypto/sha256, crypto/sha512, crypto/subtle, encoding/base32, encoding/base64, encoding/binary, encoding/csv, encoding/hex, encoding/json, encoding/xml, errors, fmt, hash, hash/crc32, hash/fnv, html, io, maps, math, math/big, math/bits, math/rand, math/rand/v2, net/url, regexp, slices, sort, strconv, strings, time, unicode, unicode/utf16, unicode/utf8. No `os`, `net`, `reflect`, `unsafe` and so on, and no `go` statements. Use `ctx.Fetch` for HTTP and `ctx.Log` for output.

## Limits

- **Time.** HTTP functions get 10s, hooks 2s (also for loading the function and its package-level variables). At the deadline the function stops wherever it is: loops, `time.Sleep`, channel waits and `ctx.DB`/`ctx.Fetch` calls all end, and the caller gets a 504 (a hook rejects its write).
- **Memory per allocation.** One `make`, `strings.Repeat`, `bytes.Repeat`, `strings.Replace`/`ReplaceAll` (and the `bytes` versions) or array may take at most 64 MiB. A bigger one panics with a message such as `make of 1099511627776 elements (1 bytes each) is over the 64 MiB limit per allocation`, which ends the call as an error (500), not the server. Arrays longer than that are a build error.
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

A second function on `{orders, on_insert}` sends the receipt once the order is committed:

```go
package main

import "tidepool"

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	res, err := ctx.Fetch("POST", "https://api.mailer.example/send", map[string]any{
		"template": "receipt", "order": w.New["id"], "total": w.New["total"],
	}, map[string]string{"Authorization": "Bearer " + ctx.Env("MAILER_KEY")})
	if err != nil || !res.OK() {
		ctx.Log("receipt not sent for order", w.New["id"], err)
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

`POST /api/v1/projects/{ref}/functions/{slug}/invoke` (MCP: `invoke_function`) runs a function without publishing anything:

- HTTP: `{"method": "POST", "path": "/", "query": {}, "headers": {}, "body": {...}}` returns `{status, headers, body, logs, error, duration_ms}`.
- Hook: `{"event": "before_insert", "table": "comments", "new": {...}, "old": {...}}` (any phase) returns `{accepted, status, error, new, logs, duration_ms}`. Everything the hook writes is rolled back. A `before_select` test also returns `scope`, the conditions it set (`[[{column, op, value}, ...], ...]`: every group must hold, any condition within one); pass `"user": {"role": "authenticated", "id": "..."}` to run it as a client.

Every invocation is recorded in the function's logs (`GET .../functions/{slug}/logs`, MCP `get_function_logs`).
