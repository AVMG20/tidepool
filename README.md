# Tidepool

An agent-first backend on [Turso](https://turso.tech). Every project gets its own Turso database with concurrent (MVCC) writes and native vectors, plus a REST API per table, realtime over WebSockets, auth, storage with image transforms, webhooks, and Go functions that run as HTTP endpoints or as hooks on every write. Everything the dashboard can do, an agent can do over MCP.

Live: https://tidepool.bitploy.nl · Docs: https://tidepool.bitploy.nl/docs

## Quick look

```js
import { createClient } from 'https://tidepool.bitploy.nl/sdk/tidepool.js'

const tp = createClient(TIDEPOOL_URL, PROJECT_REF, ANON_KEY)
const { data, error } = await tp.from('todos').select('*').eq('done', false)
```

```sh
claude mcp add --transport http tidepool https://tidepool.bitploy.nl/mcp \
  --header "Authorization: Bearer tp_pat_..."
```

## What's inside

- **Database:** one Turso file per project, a table editor, a SQL editor, foreign keys, and per-column rules (`required|max:255|email`), hidden and read-only flags, and `created()`/`updated()` timestamps.
- **Logic in code, not RLS:** Go functions (interpreted, no deploy step) attached to `before_*`, `after_*` (same transaction) and `on_*` (after commit) events.
- **APIs:** PostgREST-style REST, vector search, auth with JWTs, storage with webp/jpeg resizing and a capped render cache, realtime changes, broadcast and presence, and signed webhooks.
- **Agents:** an MCP server (`/mcp` for the account, `/mcp/{ref}` per project), OpenAPI per project, and `llms.txt`.
- **Admin:** invite-only registration, per-user storage and project quotas, and admins set with `TIDEPOOL_ADMIN_EMAILS`.

## Develop

```sh
cp .env.example .env   # set APP_KEY, TIDEPOOL_ADMIN_EMAILS
npm install
go run . migrate
npm run dev            # Go server on :8000 + Vite
```

- Tests: `go test ./...` and `npm run types:check`.
- JS client: `packages/tidepool-js`. The Vue dashboard is in `resources/js`.
- Architecture and contracts: `SPEC.md`.

Built with Laravel for Go, Inertia, Vue and shadcn-vue.
