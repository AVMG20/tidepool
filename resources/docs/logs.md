# Logs & health

Every project has one log of what ran and what failed: failed client API requests, function calls, job and schedule runs, and webhook deliveries. The project overview sums it up, so you can tell at a glance whether everything is working.

## The Logs page

Open **Logs** in a project's sidebar. Entries are newest first, grouped by day, and each is marked OK or failed:

| Source | What is logged |
| --- | --- |
| **API** | client requests to REST, auth, storage and functions that answered 400 or more (including requests with a missing or invalid key), with the method, path, status and error message |
| **Functions** | every function invocation: HTTP calls, hooks and test runs, with the trigger, status, duration and error |
| **Jobs** | every attempt of a queued job (trigger `job`) or schedule firing (trigger `cron`), such as `job #12 ok` or `job #12 attempt 1/3, retrying in 10s: …` |
| **Webhooks** | every webhook delivery attempt, with the event and the response status |

Filter by source and by level (**Errors** or **OK**); the page refreshes every 10 seconds while it is open. Function, job and webhook entries link to the function or webhook they belong to, where its own logs show the full output, including `ctx.Log` lines.

Successful client API requests aren't logged, only failures, so the API counts are error counts.

## The health card

The project **Overview** has a health card for the last 24 hours: OK and failed counts for functions, jobs and webhooks, the number of failed API requests, and the job queue (pending jobs and jobs that gave up after their last attempt). Its headline says whether everything is working, how many errors there were, or how many failed jobs need attention, and each count links to the matching filter on the Logs page.

## Reading logs from the API

```bash
curl "https://your-tidepool.example.com/api/v1/projects/<ref>/logs?level=error&limit=50" \
  -H "Authorization: Bearer tp_sk_..."
```

| Parameter | |
| --- | --- |
| `source` | `api`, `function`, `job` or `webhook` (default all) |
| `level` | `ok` or `error` (default both) |
| `limit` | 1-200, default 50 |
| `before` | the `id` of the last entry you got, for the next page |

Each entry has:

```json
{
  "id": "req-1842",
  "source": "api",
  "level": "error",
  "title": "POST /rest/v1/ab12cd34/orders",
  "detail": "total must be positive",
  "status": 422,
  "duration_ms": 3.4,
  "trigger": "rest",
  "at": "2026-12-21T09:30:12Z"
}
```

`function` (the slug) is set on function and job entries and `link` (a dashboard path) on those and webhook entries; `trigger` is the function's trigger (`http`, a hook event, `job`, `cron`, `test`), the webhook's event, or the API surface (`rest`, `auth`, `storage`, `functions`). The endpoint needs the `functions:write` scope.

Agents use the MCP tool `get_project_logs` with the same `source`, `level`, `limit` and `before`. A good habit after every change: `get_project_logs { "level": "error" }`.

## Retention

- Failed API requests: the newest 1,000 per project.
- Function and job runs: the newest 500 per function, the same as the function's own logs.
- Webhook deliveries: the newest 200 per webhook.
