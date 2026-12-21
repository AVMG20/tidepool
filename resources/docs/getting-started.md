# Getting started

Tidepool gives every project a Turso database with a REST API, auth, storage, realtime, Go functions and webhooks. This page goes from an empty install to reading and writing rows.

> Building with an agent? Tell it to read `https://your-tidepool.example.com/skill.md`. See [MCP & agents](/docs/mcp).

## What a project includes

Each project is one Turso database file plus the HTTP surfaces around it. Every URL contains the project's **ref**, a 20-letter id.

| Feature | Endpoint |
| --- | --- |
| REST | `/rest/v1/<ref>/<table>` |
| Auth | `/auth/v1/<ref>` |
| Storage | `/storage/v1/<ref>` |
| Realtime | `wss://…/realtime/v1/<ref>` |
| Functions | `/functions/v1/<ref>/<slug>` |
| Management API | `/api/v1/projects/<ref>` |
| MCP | `/mcp/<ref>` |

There is no row-level security. Keys grant coarse [scopes](/docs/tokens), and fine-grained rules live in [Go hooks](/docs/functions).

## Creating a project

Click **New project** in the dashboard. You get an anon key (`tp_anon_…`, safe for browsers) and a service key (`tp_sk_…`, shown once, keep it on servers).

An agent or script can do the same with an [account token](/docs/tokens#account-tokens):

```bash
curl -X POST https://your-tidepool.example.com/api/v1/projects \
  -H "Authorization: Bearer tp_pat_..." \
  -H "Content-Type: application/json" \
  -d '{"name": "todo app"}'
```

The response holds `project`, `anon_key` and `service_key`.

### Dashboard features

A new project's sidebar shows only the basics: overview, Table editor, SQL editor, Database, API keys and settings. Authentication, Storage, Functions, Realtime, Webhooks, Logs, API docs and MCP & agents appear once you switch them on under **Settings → Features** (or **+** at the bottom of the sidebar), or as soon as the project uses them, for example when it has a bucket, a function or end users. Features only shape the dashboard: every API and MCP tool works whether a feature is on or not.

Agents and scripts can switch them with an account token, or with the `set_project_features` MCP tool:

```bash
curl -X PATCH https://your-tidepool.example.com/api/v1/projects/<ref>/features \
  -H "Authorization: Bearer tp_pat_..." \
  -H "Content-Type: application/json" \
  -d '{"storage": true, "realtime": false}'
```

Keys are `auth`, `storage`, `functions`, `realtime`, `webhooks`, `logs`, `docs` and `mcp`. `GET` on the same URL lists each feature with `enabled`, `in_use` and `visible`.

## Creating a table

Use the Table editor, the SQL editor or the management API. A table without a primary key gets an `id`: an auto-increment integer, or a UUID with `"id_type": "uuid"`. `timestamps` adds `created_at` and `updated_at`.

```bash
curl -X POST https://your-tidepool.example.com/api/v1/projects/<ref>/tables \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{
    "name": "todos",
    "id_type": "uuid",
    "timestamps": true,
    "columns": [
      {"name": "title", "type": "text", "not_null": true},
      {"name": "done", "type": "boolean", "not_null": true, "default": "false"}
    ]
  }'
```

Column types are `text`, `integer`, `real`, `numeric`, `boolean`, `json`, `datetime`, `date`, `uuid`, `blob` and `vector` (with `dimensions`). Defaults accept `now()`, `uuid()` (random) and `uuid7()` (time-ordered).

## Installing the client

Download the client and its types next to your code:

```bash
curl -O https://your-tidepool.example.com/sdk/tidepool.js -O https://your-tidepool.example.com/sdk/tidepool.d.ts
```

Or import it straight from your install, no bundler needed:

```html
<script type="module">
  import { createClient } from 'https://your-tidepool.example.com/sdk/tidepool.js'
</script>
```

## Reading rows

Create a client with the install URL, the project ref and the anon key. Every call resolves to `{ data, error }`.

```ts
import { createClient } from './tidepool.js'

const tp = createClient('https://your-tidepool.example.com', '<ref>', 'tp_anon_...')

const { data: todos, error } = await tp
  .from('todos')
  .select('id,title,done')
  .eq('done', false)
  .order('created_at', { ascending: false })
  .limit(20)
```

The same request over HTTP:

```bash
curl 'https://your-tidepool.example.com/rest/v1/<ref>/todos?select=id,title,done&done=eq.false&order=created_at.desc&limit=20' \
  -H "Authorization: Bearer tp_anon_..."
```

## Writing rows

The anon key can only read. Sign a user in first (their token can write), or write from a server with a service key.

```ts
await tp.auth.signInWithPassword({ email: 'ada@example.com', password: 'correct horse' })

const { data, error } = await tp.from('todos').insert({ title: 'Ship it' })
```

## Listening to changes

Subscribe to a table and receive every committed insert, update and delete.

```ts
tp.channel('todos')
  .on('change', { table: 'todos', event: '*' }, (change) => {
    console.log(change.type, change.record)
  })
  .subscribe()
```

## Adding a business rule

Rules are Go hooks. Create a function, attach it to `todos` on `before_insert`, and save:

```go
package main

import (
	"strings"

	"tidepool"
)

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	title, _ := w.New["title"].(string)
	if strings.TrimSpace(title) == "" {
		return tidepool.Reject(422, "a todo needs a title")
	}
	return nil
}
```

An insert with an empty title now fails with `422` and your message.

## Connecting an agent

Create a project token on the **API keys** page and add the MCP server to your agent:

```bash
claude mcp add --transport http tidepool https://your-tidepool.example.com/mcp/<ref> \
  --header "Authorization: Bearer tp_sk_..."
```

The agent can now change the schema, query rows, write functions and read their logs. See [MCP & agents](/docs/mcp).
