# Jobs & schedules

Slow or flaky work (emails, embeddings, third-party APIs) doesn't belong in a request or a write. Queue it as a job and a function's `Job` runs it in the background, with retries. Give a function cron `schedules` and every firing queues a job too, so timed work gets the same durability, retries and logs.

## The Job entry point

A function runs jobs when it defines `Job`, next to (or instead of) `Handle` and `Hook`:

```go
package main

import "tidepool"

func Job(ctx *tidepool.Context, job *tidepool.Job) error {
	var in struct {
		OrderID int64 `json:"order_id"`
	}
	if err := job.JSON(&in); err != nil {
		return err
	}
	ctx.Log("sending the receipt for order", in.OrderID, "attempt", job.Attempt)
	// ... returning an error retries the job
	return nil
}
```

`tidepool.Job` has:

| Field | |
| --- | --- |
| `ID` | the job's id |
| `Function` | the slug of the function running it |
| `Schedule` | the cron expression that queued it, `""` for a queued job |
| `Payload` | the raw JSON payload, `null` for schedules; decode it with `job.JSON(&v)` |
| `Attempt`, `MaxAttempts` | this attempt (from 1) and how many there are (3) |
| `QueuedAt` | when the job was queued |

Return `nil` when the work is done and the job is removed. Return an error (or panic, or run past 30 seconds) and it is retried.

## Queueing a job

From any function, `ctx.Queue` queues a job for the `Job` of a function in the same project, and `ctx.QueueIn` waits at least the given delay first:

```go
// after_insert on orders
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	return ctx.Queue("receipts", map[string]any{"order_id": w.New["id"]})
}
```

```go
// a reminder a day later, from Handle
err := ctx.QueueIn(24*time.Hour, "reminders", map[string]any{"user": ctx.User.ID})
```

- The target must be an existing function in this project with a `Job`; use `ctx.Function` to queue for the function itself.
- The payload is encoded as JSON, at most 64 KiB. Queue an id rather than a whole row, and read the row in `Job`.
- **Only on commit.** Queued from a `before_*` or `after_*` hook, the job is stored only if the write commits. A `Reject`, a failed write or a hook test queues nothing, so you never send a receipt for an order that didn't happen. From `Handle`, an `on_*` hook or another `Job`, the job is queued right away.

You can also queue a job from outside, for example a backfill, with a key that has `functions:write`:

```bash
curl -X POST https://your-tidepool.example.com/api/v1/projects/<ref>/functions/receipts/jobs \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{"payload": {"order_id": 42}, "delay_seconds": 0}'
```

## Retries and failures

Jobs start within about a second of being due. Each job gets 3 attempts:

| Attempt | When it fails |
| --- | --- |
| 1 | retried after 10 seconds |
| 2 | retried after 40 seconds (10s × attempt²) |
| 3 | marked `failed` and kept |

A job whose function is disabled or has no `Job` fails the same way, with an error saying so. Failed jobs stay in the queue (the newest 100 per project) with their `last_error`, so you can read what went wrong, fix the function and retry them. Successful jobs are removed; their output is in the function's logs.

A job may run more than once: after a server crash mid-run (it is put back after its timeout), or when an attempt did part of its work before failing. Write jobs so that running twice is harmless, for example by checking whether the email was already sent.

## Schedules

Give a function `schedules` to run its `Job` on a timer. In the dashboard, add them in the function editor; through the API, set them on create or update:

```bash
curl -X PATCH https://your-tidepool.example.com/api/v1/projects/<ref>/functions/cleanup \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{"schedules": ["*/15 * * * *", "0 3 * * mon-fri"]}'
```

Each firing queues a job with `job.Schedule` set to the expression and a `null` payload:

```go
func Job(ctx *tidepool.Context, job *tidepool.Job) error {
	if job.Schedule == "" {
		return nil // a queued job, not a schedule
	}
	_, err := ctx.DB.Exec("DELETE FROM sessions WHERE expires_at < datetime('now')")
	return err
}
```

- Schedules run in **UTC**.
- A function has at most 10 schedules, and one with schedules must define `Job` (saving fails otherwise).
- A disabled function's schedules don't fire.
- Each firing is queued once, however many servers run Tidepool. If the server was down, firings from the last few minutes are caught up when it comes back; older ones are skipped.

### Cron syntax

Five fields, separated by spaces:

| Field | Values |
| --- | --- |
| minute | 0-59 |
| hour | 0-23 |
| day of month | 1-31 |
| month | 1-12 or `jan`-`dec` |
| day of week | 0-7 (0 and 7 are Sunday) or `sun`-`sat` |

Each field takes `*`, a value, a range (`9-17`), a list (`1,15`) and steps (`*/5`, `0-30/10`). When both day fields are restricted, a day matching either one is enough, as in standard cron: `0 9 1 * mon` runs on the 1st and on every Monday.

| Expression | Runs |
| --- | --- |
| `*/5 * * * *` | every 5 minutes |
| `0 * * * *` or `@hourly` | at the start of every hour |
| `0 0 * * *` or `@daily` | at midnight UTC (`@midnight` works too) |
| `0 9 * * mon-fri` | 09:00 UTC on weekdays |
| `30 2 1 * *` | 02:30 UTC on the 1st of each month |
| `@weekly`, `@monthly`, `@yearly` | Sunday, the 1st, 1 January at midnight (`@annually` = `@yearly`) |

## Testing a job

Run `Job` once, right away, without the queue or retries. Its writes are kept.

```bash
curl -X POST https://your-tidepool.example.com/api/v1/projects/<ref>/functions/receipts/invoke \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{"job": {"order_id": 42}}'
```

Send `{"schedule": "@daily"}` instead to run it as if that schedule fired. The response is `{ok, error, logs, duration_ms}`. The function editor's **Jobs** tab has the same "Run a job" form.

## Watching the queue

The function editor's **Jobs** tab lists the function's pending, running and failed jobs with their attempts and last error, and lets you retry or delete them. Every run is also in the function's logs, with trigger `job` (queued) or `cron` (a schedule), and on the project's [Logs](/docs/logs) page.

| Request | |
| --- | --- |
| `POST …/functions/<slug>/jobs` | queue a job: `{payload, delay_seconds}` |
| `GET …/jobs?function=&status=&limit=` | pending, running and failed jobs, newest first (`status` is `pending`, `running` or `failed`) |
| `POST …/jobs/<id>/retry` | run a failed job again now, with its attempts reset |
| `DELETE …/jobs/<id>` | drop a job |
| `GET …/schedules` | every schedule with its function, `enabled` and `next_run` |

All under `/api/v1/projects/<ref>`, with the `functions:write` scope. Agents use the MCP tools `queue_job`, `list_jobs`, `retry_job`, `delete_job` and `list_schedules`, and `invoke_function` with `job` or `schedule` to test.

## Limits

- 30 seconds per attempt, 3 attempts.
- 64 KiB per payload.
- 10,000 pending jobs per project, and 1,000 jobs queued by the hooks of one write.
- Up to 8 jobs run at once per server, at most 4 of them from one project, so a job may start a little after its time when the queue is busy.
- 10 schedules per function, at most one firing per minute each.
