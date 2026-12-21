# Tidepool functions SDK

Functions are Go source files (`package main`) interpreted at runtime, so saving deploys them. A function can serve HTTP, run as hooks on row writes, or both. Business rules live here: there is no RLS, keys only grant coarse scopes.

```go
package main

import "tidepool"

// HTTP: any method on /functions/v1/{ref}/{slug} (and /{slug}/sub/path).
func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {
	return map[string]any{"ok": true}, nil
}

// Hooks: runs for the {table, event} pairs in the function's hooks.
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	return nil
}
```

## Triggers

- **HTTP** (`http: true`): `Handle` answers every method. Non-public functions need a key (`Authorization: Bearer <key>` or `apikey`); public ones accept anonymous calls. Timeout: 10s.
- **Hooks**: events `before_insert`, `before_update`, `before_delete`, `after_insert`, `after_update`, `after_delete` on a table (or `"*"` for every table). Timeout: 2s.
  - **Before** hooks run inside the write's transaction for writes made through REST, MCP, the dashboard and the SDK's `ctx.DB.Insert/Update/Delete`. Return an error to reject the write (the whole request fails); change `w.New` to change what is written. Raw SQL (`/sql`, `ctx.DB.Exec`) does not run hooks.
  - **After** hooks run asynchronously after commit (within about a second). They cannot reject anything. Beware of loops: an after hook that writes to the table it watches triggers itself again.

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

`Op` (`insert`, `update`, `delete`), `Table`, `New map[string]any` (values being written: the changed columns for updates, nil for deletes), `Old map[string]any` (the current row for updates and deletes), `User` and `Source` (`rest`, `mcp`, `dashboard`, `function`, ...).

Values in `New` arrive as the client sent them: JSON numbers are `float64`, booleans `bool`. Values read with `ctx.DB` are SQL values: integers `int64`, reals `float64`, text `string`, blobs `[]byte`, NULL `nil` (booleans are stored as `int64` 0/1).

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

- `Query`, `First` and `Exec` run raw SQL with `?` placeholders. Inside a before hook they run in the write's transaction (they see the row being written and roll back with it).
- `Select`, `Insert`, `Update` and `Delete` use the data plane: column types are converted (JSON, booleans, vectors), before hooks run, and changes reach realtime, webhooks and after hooks. They are not available inside before hooks (use `Exec`). `Where` matches equal values (`nil` matches NULL); use `Query` for anything more complex.
- Functions act with the service role: they can read and write every table.

## Rejecting

```go
return tidepool.Reject(403, "only the author can edit a post")
```

`Reject(status, message)` returns an error with an HTTP status (400-599, default 422). In a hook it rejects the write and the client receives that status and message. Returning any other error from a hook rejects with 422.

## Imports

`tidepool` plus these standard packages: bytes, cmp, crypto/aes, crypto/cipher, crypto/ed25519, crypto/hmac, crypto/md5, crypto/rand, crypto/sha1, crypto/sha256, crypto/sha512, crypto/subtle, encoding/base32, encoding/base64, encoding/binary, encoding/csv, encoding/hex, encoding/json, encoding/xml, errors, fmt, hash, hash/crc32, hash/fnv, html, io, maps, math, math/big, math/bits, math/rand, math/rand/v2, net/url, regexp, slices, sort, strconv, strings, time, unicode, unicode/utf16, unicode/utf8. No `os`, `net`, `reflect`, `unsafe` and so on, and no `go` statements. Use `ctx.Fetch` for HTTP and `ctx.Log` for output.

## Example: business rules as a hook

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
- Hook: `{"event": "before_insert", "table": "comments", "new": {...}, "old": {...}}` returns `{accepted, status, error, new, logs, duration_ms}`. SQL the hook runs is rolled back.

Every invocation is recorded in the function's logs (`GET .../functions/{slug}/logs`, MCP `get_function_logs`).
