# Table hooks

A hook is a Go function that runs on every write to a table, whether it comes from the REST API, an agent over MCP, the dashboard or another function. Hooks are where a Tidepool project keeps its business rules. A read hook, `before_select`, decides which rows your app's users can read.

## Adding a hook

Open a table in the table editor and switch to **Hooks**. Each phase has an **Add** button that creates a function from a starter template, or attaches a function you already have. Through the API, list the table and event in the function's `hooks`:

```bash
curl -X POST https://your-tidepool.example.com/api/v1/projects/<ref>/functions \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{"slug": "orders-before-insert", "hooks": [{"table": "orders", "event": "before_insert"}], "source": "..."}'
```

One function can serve several hooks. Use `"*"` as the table to run on every table, or `storage.<bucket>` to watch a bucket's files (see [Storage hooks](#storage-hooks)).

## The write lifecycle

Every insert, update and delete passes through three phases:

| Phase | Events | Runs | Can reject |
| --- | --- | --- | --- |
| before | `before_insert`, `before_update`, `before_delete` | in the transaction, before the row is written | yes |
| after | `after_insert`, `after_update`, `after_delete` | in the same transaction, after the row is written | yes, and everything rolls back |
| on | `on_insert`, `on_update`, `on_delete` | after commit, asynchronously | no |

Use **before** to validate and fill in values, **after** to change other tables in the same transaction, and **on** for emails and HTTP calls that must not slow down or break the write. Raw SQL (`/sql`, `ctx.DB.Exec` outside a hook) skips hooks.

## Scoping reads

Write hooks don't run on reads, so without a read scope any client can read every row. Two ways to limit it, for clients only (the anon key and signed-in users; the service role, MCP, the dashboard and functions always see everything):

**The owner column, no code.** Turn on **Owner** for a text or uuid column such as `user_id` (column settings, or `{"owner": true}` on the column API). A signed-in user's insert sets it to their id, they can't set or change it, and they only read, update, delete and receive realtime changes of their own rows. The anon key sees nothing and gets 401 on writes.

```bash
curl -X PATCH https://your-tidepool.example.com/api/v1/projects/<ref>/tables/todos/columns/user_id \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{"owner": true}'
```

**A `before_select` hook, for anything else.** It runs before every client read and adds conditions with `w.Where`, `w.Filter` and `w.Or`. Posts are visible if they are public or yours:

```go
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	if ctx.User.ID == "" {
		w.Where("public", true) // the anon key
		return nil
	}
	w.Or(tidepool.Eq("public", true), tidepool.Eq("user_id", ctx.User.ID))
	return nil
}
```

The conditions are ANDed with the client's own filters, and apply to selects, counts, `nearest`, the rows a client's update or delete can touch (others are left alone: 0 rows), and realtime. `tidepool.Reject(401, "sign in first")` denies the read; an error or timeout denies it too. Conditions are plain column comparisons (`eq`, `neq`, `gt`, `gte`, `lt`, `lte`, `in`, `is`), so they may use hidden columns, and the owner column and read hooks stack.

## The hook function

A hook gets the context and the write. `w.New` holds the values being written (only the changed columns on update, nil on delete); `w.Old` holds the current row on update and delete.

```go
package main

import "tidepool"

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	ctx.Log(w.Op, w.Table, w.New, w.Old)
	return nil
}
```

## Rejecting a write

Return `tidepool.Reject(status, message)` from a before or after hook. The client gets that status and message, and nothing is stored.

```go
if w.Old["status"] == "shipped" {
	return tidepool.Reject(409, "shipped orders cannot be changed")
}
```

The JS client sees it as `error.status === 409` with `error.message` set to your text.

## Enriching read-only fields

Changes to `w.New` in a before hook are written. Mark a column **read-only for clients** in its column settings, and only hooks and the service role can set it:

```go
title, _ := w.New["title"].(string)
w.New["slug"] = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(title), " ", "-"))
```

## Example: a webshop

Three hooks keep a small shop consistent. The tables are `products (id, name, price, stock, active)` and `orders (id, product_id, quantity, unit_price, customer_id, status)`, with `unit_price` and `customer_id` read-only for clients.

**`before_insert` on `orders`** checks the order and copies the current price, so a client can't choose its own:

```go
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	qty, _ := w.New["quantity"].(float64) // JSON numbers arrive as float64
	if qty < 1 {
		return tidepool.Reject(422, "quantity must be at least 1")
	}
	product, err := ctx.DB.First("SELECT price, active FROM products WHERE id = ?", w.New["product_id"])
	if err != nil {
		return err
	}
	if product == nil || product["active"] != int64(1) {
		return tidepool.Reject(422, "this product is not for sale")
	}
	w.New["unit_price"] = product["price"]
	w.New["customer_id"] = ctx.User.ID
	return nil
}
```

**`after_insert` on `orders`** takes the quantity out of stock in the same transaction. If there isn't enough, the order is rolled back too:

```go
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	n, err := ctx.DB.Exec(
		"UPDATE products SET stock = stock - ? WHERE id = ? AND stock >= ?",
		w.New["quantity"], w.New["product_id"], w.New["quantity"],
	)
	if err != nil {
		return err
	}
	if n == 0 {
		return tidepool.Reject(409, "not enough stock")
	}
	return nil
}
```

**`on_insert` on `orders`** sends the confirmation email after the commit. If the email API is down, the order still stands:

```go
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	_, err := ctx.Fetch("POST", "https://api.example-mail.com/send", map[string]any{
		"template": "order-confirmation",
		"order_id": w.New["id"],
	}, map[string]string{"Authorization": "Bearer " + ctx.Env("MAIL_API_KEY")})
	return err
}
```

## Queueing slow work

A hook should finish in milliseconds. Anything slow or that must not be lost when a call fails (sending an email, calling an embeddings API) is better queued as a job from an `after_*` hook than done in an `on_*` hook:

```go
// after_insert on orders
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	return ctx.Queue("order-emails", map[string]any{"order_id": w.New["id"]})
}
```

The job is only queued if the write commits, runs in the background within a second, and is retried up to 3 times when the `order-emails` function's `Job` returns an error. See [background jobs](/docs/functions#background-jobs).

## Testing a hook

Invoke a hook without writing anything. Its SQL is rolled back:

```bash
curl -X POST https://your-tidepool.example.com/api/v1/projects/<ref>/functions/orders-before-insert/invoke \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{"event": "before_insert", "table": "orders", "new": {"product_id": 1, "quantity": 2}}'
```

The response is `{accepted, status, error, new, logs, duration_ms}`; `new` shows the row as the hook left it.

A `before_select` test returns the `scope` it set. Pass `user` to run it as a client:

```bash
curl -X POST https://your-tidepool.example.com/api/v1/projects/<ref>/functions/posts-visible/invoke \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{"event": "before_select", "table": "posts", "user": {"role": "authenticated", "id": "u1"}}'
```

```json
{"accepted": true, "status": 200, "scope": [[{"column": "public", "op": "eq", "value": true}, {"column": "user_id", "op": "eq", "value": "u1"}]], "logs": [], "duration_ms": 0.4}
```

## Disabling a hook

Turn a function off with the switch in the Hooks view, or `PATCH .../functions/<slug>` with `{"enabled": false}`. A disabled function skips all of its hooks and its HTTP endpoint. To detach it from one table, remove that `{table, event}` from its `hooks`.

## Storage hooks

Hooks can also watch a bucket's files. Use `storage.<bucket>` as the table (or `storage.*` for every bucket) with one of these events:

| Event | Runs | Can reject | The file |
| --- | --- | --- | --- |
| `before_upload` | after the file is received, before it is stored | yes: the upload fails and nothing is replaced | `w.New` |
| `on_upload` | after the file is stored, asynchronously | no | `w.New` |
| `on_delete` | after the file is deleted, asynchronously | no | `w.Old` |

The file is a map with `bucket`, `name` (its path inside the bucket), `size` in bytes (`int64`) and `content_type`. `w.User` is whoever uploaded or deleted it. A table hook on `"*"` doesn't run for storage.

```go
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	if w.Phase == "before" && w.New["size"].(int64) > 2_000_000 && ctx.User.Role != "service" {
		return tidepool.Reject(413, "avatars must be under 2 MB")
	}
	return nil
}
```

```bash
-d '{"slug": "avatar-rules", "hooks": [{"table": "storage.avatars", "event": "before_upload"}], "source": "..."}'
```

## Limits

Hooks time out after 2 seconds; a before or after hook that times out rejects the write, and a read hook that times out denies the read. Read hooks only write to the function's logs when they fail or log something. `on_*` hooks are best-effort: they run once, and failures show up in the function's logs; queue a job for work that must be retried. An `on_*` hook that writes to the table it watches triggers itself again, so guard against loops.
