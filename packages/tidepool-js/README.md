# @tidepool/js

The JavaScript client for Tidepool, a self-hosted backend on Turso: REST queries with filters and counts, vector search, SQL, end-user auth, storage with image transforms, Go functions and realtime channels.

- Zero runtime dependencies, about 10 KB gzipped
- Strict TypeScript types, generics for your row shapes
- Every call resolves to `{ data, error }` and never throws for API errors
- Works in browsers, Node 18+, Deno, Bun and edge runtimes
- API modelled on supabase-js

```ts
import { createClient } from './tidepool.js'

const tp = createClient('https://your-tidepool.example.com', '<ref>', 'tp_anon_...')

const { data, error, count } = await tp
  .from('todos')
  .select('id,title', { count: 'exact' })
  .eq('done', false)
  .order('created_at', { ascending: false })
  .limit(20)
```

## Contents

- [Install](#install)
- [createClient](#createclient)
- [Results and errors](#results-and-errors)
- [Reading rows](#reading-rows)
- [Writing rows](#writing-rows)
- [Vector search](#vector-search)
- [SQL](#sql)
- [Auth](#auth)
- [Storage](#storage)
- [Functions](#functions)
- [Realtime](#realtime)
- [TypeScript](#typescript)
- [Development](#development)

## Install

Every Tidepool install serves the client as a single ES module, with types beside it. Download both next to your code:

```bash
curl -O https://your-tidepool.example.com/sdk/tidepool.js -O https://your-tidepool.example.com/sdk/tidepool.d.ts
```

Or import it straight from the server:

```ts
import { createClient } from 'https://your-tidepool.example.com/sdk/tidepool.js'
```

## createClient

```ts
import { createClient } from './tidepool.js'

const tp = createClient(
  'https://your-tidepool.example.com', // the install's URL
  '<ref>',                              // the project ref
  'tp_anon_...',                        // a key: anon in browsers, service on servers
)
```

The fourth argument holds options:

```ts
const tp = createClient(url, ref, key, {
  headers: { 'X-App-Version': '1.4.0' },   // sent with every HTTP request
  fetch: customFetch,                      // defaults to globalThis.fetch
  auth: {
    persistSession: true,                  // default: true when localStorage exists
    storageKey: 'tidepool.auth.<ref>',     // default
    storage: myStorage,                    // anything with getItem/setItem/removeItem
  },
  realtime: {
    url: 'wss://...',                      // default: derived from the URL
    WebSocket: WS,                         // for runtimes without a global WebSocket
    heartbeatIntervalMs: 25000,
    maxReconnectDelayMs: 30000,
  },
})
```

Requests carry `Authorization: Bearer <token>`, where the token is the signed-in user's access token if there is one, and the key otherwise. Use `tp.setKey(newKey)` to swap the key later.

## Results and errors

Every method resolves to a result object and never throws for HTTP or network errors:

```ts
type Result<T> =
  | { data: T;    error: null;          count: number | null; status: number }
  | { data: null; error: TidepoolError; count: null;          status: number }

interface TidepoolError {
  code: string            // 'not_found', 'forbidden', 'rejected', 'sql_error', 'network_error', ...
  message: string
  status: number          // HTTP status, 0 when the request never reached the server
  statement_index?: number // SQL only
  details?: unknown        // SQL only: { results } of the statements that ran
  fields?: Record<string, string[]> // validation_failed only: messages per column
  retry_after?: number     // 429 only: seconds to wait before trying again
}
```

Check `error` first; TypeScript then narrows `data` to the success type.

```ts
const { data, error } = await tp.from('todos').select()
if (error) throw new Error(error.message)
data.forEach((todo) => console.log(todo.title))
```

A rejection from a Go hook arrives as `code: 'rejected'` with the status and message the hook chose.

When a write breaks a column's validation rules, the error is a 422 with `code: 'validation_failed'` and the messages per column in `fields`:

```ts
const { error } = await tp.from('posts').insert({ title: '' })
if (error?.code === 'validation_failed') {
  console.log(error.fields) // { title: ['The title field is required.'] }
}
```

## Reading rows

`from(table).select(columns?, options?)` starts a query. Columns are comma separated; leave them out or pass `'*'` for all.

```ts
const { data } = await tp.from('todos').select('id,title,done')
```

Queries are thenable: `await` them, or call `.then()`. Nothing is sent until then.

### Filters

| Method | Meaning | Query string |
| --- | --- | --- |
| `.eq(col, v)` | equals | `col=eq.v` |
| `.neq(col, v)` | not equal | `col=neq.v` |
| `.gt(col, v)` / `.gte(col, v)` | greater than (or equal) | `col=gt.v` |
| `.lt(col, v)` / `.lte(col, v)` | less than (or equal) | `col=lt.v` |
| `.like(col, pattern)` | case-sensitive match, `%` wildcard | `col=like.%25ship%25` |
| `.ilike(col, pattern)` | case-insensitive match | `col=ilike.%25ship%25` |
| `.is(col, null \| true \| false)` | `IS NULL`, `IS TRUE`, `IS FALSE` | `col=is.null` |
| `.in(col, values)` | one of the values | `col=in.(1,2,3)` |
| `.not(col, op, v)` | negates any operator | `col=not.in.(1,2)` |
| `.match(col, op, v)` | any operator by name | |

Filters combine with AND. You can filter the same column twice:

```ts
await tp.from('people').select().gte('age', 18).lt('age', 65)
await tp.from('posts').select().not('deleted_at', 'is', null)
await tp.from('posts').select().in('status', ['draft', 'in review'])
```

Values in `in()` that contain commas, quotes, parentheses or spaces are quoted for you.

### Related rows

`select()` follows foreign keys in both directions, up to three levels deep:

```ts
await tp.from('posts').select('id, title, comments(id, body)')            // comments: a list
await tp.from('comments').select('body, post:posts(title)')               // post: one object or null
await tp.from('posts').select('title, tags(name), comments(count)')       // many-to-many, and a count
await tp.from('posts').select('title, author:people!author_id(name)')     // picks one of two foreign keys

await tp.from('posts').select('title, comments!inner(body)')              // !inner drops posts without a match
  .eq('comments.approved', true)
  .order('id', { ascending: false, referencedTable: 'comments' })
  .limit(3, { referencedTable: 'comments' })                              // per post
```

### Ordering and paging

```ts
await tp.from('todos').select()
  .order('done')                                  // ascending
  .order('created_at', { ascending: false })      // then newest first
  .limit(20)                                      // default 100, max 1000
  .offset(40)

await tp.from('todos').select().range(0, 9)       // rows 0-9 inclusive
```

### Counting

Pass `{ count: 'exact' }` to get the total number of matching rows (ignoring `limit`) in `count`:

```ts
const { data, count } = await tp.from('todos').select('*', { count: 'exact' }).range(0, 24)
console.log(`showing ${data?.length} of ${count}`)

const { count: open } = await tp.from('todos').select('*', { count: 'exact', head: true }).eq('done', false)
```

`head: true` skips the rows and returns only the count.

### One row

```ts
const { data: todo, error } = await tp.from('todos').select().eq('id', 42).single()
// error.code === 'not_found' when nothing matches, 'multiple_rows' when more than one does

const { data: maybe } = await tp.from('todos').select().eq('slug', 'x').maybeSingle()
// null when nothing matches
```

### Cancelling

```ts
const controller = new AbortController()
const query = tp.from('todos').select().abortSignal(controller.signal)
controller.abort()
```

## Writing rows

Writes need a key or user with `data:write`. Each resolves to the affected rows as stored, including defaults and generated ids.

```ts
// insert one or many
const { data: created } = await tp.from('todos').insert({ title: 'Ship it' })
await tp.from('todos').insert([{ title: 'a' }, { title: 'b' }])

// update the rows matching the filters
await tp.from('todos').update({ done: true }).eq('id', 1)

// delete the rows matching the filters
const { data: removed } = await tp.from('todos').delete().in('id', [1, 2])
```

Chaining `.select('id,title')` after a write is accepted for supabase-js compatibility. `.single()` works on writes too:

```ts
const { data: todo } = await tp.from('todos').insert({ title: 'One' }).select().single()
```

JSON columns take objects and arrays, boolean columns take `true`/`false`, vector columns take arrays of numbers.

## Vector search

Store embeddings in a `vector(n)` column (`F32_BLOB(n)`), then find the nearest rows:

```ts
const { data } = await tp
  .from('documents')
  .nearest('embedding', queryVector, { k: 5, metric: 'cosine' })
  .select('id,title,url')
  .eq('lang', 'en')

// data: [{ id, title, url, _distance }, ...], closest first
```

`metric` is `cosine` (default), `l2` or `dot`. `k` defaults to 10. Filters narrow the candidates before ranking. The vector can be a plain array or a `Float32Array` and must match the column's dimensions.

## SQL

`tp.sql(query, params?)` runs one or more statements through the management API. It needs a key with the `sql` scope, which is a service key: never put one in a browser.

```ts
const { data: results, error } = await tp.sql('select count(*) as n from todos')
console.log(results?.[0]?.rows) // [[12]]

await tp.sql('update todos set done = ? where id = ?', [true, 1])
```

Each result has `statement`, `columns`, `rows` (arrays), `rows_affected`, `last_insert_id` and `duration_ms`. Parameters work with a single statement only. On failure, `error.statement_index` is the 0-based index of the statement that failed and `error.details.results` holds the results of the statements before it.

## Auth

End users live in your project, separate from Tidepool accounts. Their access tokens are JWTs valid for an hour, with `data:read`, `data:write` and `realtime`; the session's refresh token keeps them signed in until they go 30 days without a visit.

```ts
const { data, error } = await tp.auth.signUp({
  email: 'ada@example.com',
  password: 'correct horse',               // 6-72 characters
  options: { data: { name: 'Ada' } },       // fills columns of the users table
})
// data.session is set: sign-up signs the user in

await tp.auth.signInWithPassword({ email: 'ada@example.com', password: 'correct horse' })

const { data: { user } } = await tp.auth.getUser()        // asks the server
const { data: { session } } = await tp.auth.getSession()  // local; refreshes an expired token first

await tp.auth.updateUser({ data: { name: 'Ada Lovelace' } })                              // their users row
await tp.auth.updateUser({ password: 'new password', currentPassword: 'correct horse' }) // ends other sessions
await tp.auth.refreshSession()                              // refresh now (done automatically)
await tp.auth.signOut()                                     // ends the session on the server
await tp.auth.signOut({ scope: 'global' })                  // ... on every device
```

After sign-in, every request (REST, storage, functions, realtime) uses the user's token. The session is kept in `localStorage` under `tidepool.auth.<ref>` and restored on the next page load; tabs stay in sync through `storage` events. Turn this off with `auth: { persistSession: false }`. The client refreshes the access token a minute before it expires, when a page loads with an expired one, and once after a 401 (then retries the request). Tabs take turns through Web Locks, so one refresh serves them all. Only a refused refresh (session expired, revoked or signed out elsewhere) signs the user out; network errors keep the session.

### Profiles: the users table

Every project has a `users` table with one row per end user, and you shape it like any other table in the Table Editor: add columns, defaults, rules, hidden and read-only flags, or foreign keys from other tables to `users.id`. New projects start with `name` and `avatar_url`.

- `signUp({ options: { data } })` fills the new user's row. A key that isn't a column, or that end users may not set (a read-only column such as `role`), fails with a 400 and nothing is created.
- `getUser()` (and `session.user`) returns the row merged into the user: `user.name`, `user.avatar_url`, your own columns. Hidden columns are left out.
- `updateUser({ data })` updates the row with the same checks as a REST update (rules and hooks included), and keeps the session.
- The row is also a normal table for REST and realtime: `tp.from('users').select()` returns only the signed-in user's own row (`id` is the owner column); the anon key sees none.

`id`, `email`, `created_at`, `last_sign_in_at` and `email_confirmed_at` are kept in sync by Tidepool Auth: nobody can set them, and they can't be dropped, renamed or retyped. Rows are created on sign-up and deleted with the user, never through REST.

```ts
import type { User } from './tidepool.js'

type Profile = { name: string | null; username: string | null; role: string }
const { data } = await tp.auth.getUser()
const user = data.user as User<Profile>
```

The user also carries `has_password` (false for OAuth-only users), `email_confirmed_at` and `identities` (connected providers: `{ provider, email, created_at, last_sign_in_at }`).

Listen for changes:

```ts
const { data: { subscription } } = tp.auth.onAuthStateChange((event, session) => {
  // 'INITIAL_SESSION' | 'SIGNED_IN' | 'TOKEN_REFRESHED' | 'SIGNED_OUT' | 'USER_UPDATED' | 'TOKEN_EXPIRED'
})
subscription.unsubscribe()
```

The callback fires once right away with `INITIAL_SESSION`. If your server issues tokens, hand them to the client with `tp.auth.setSession(accessToken, refreshToken)`.

Sign in with an OAuth provider enabled on the project (`github`, `google`, `discord` or a custom connection's slug). `redirectTo` must be on the project's redirect allowlist:

```ts
await tp.auth.signInWithOAuth({ provider: 'github', options: { redirectTo: 'https://app.example.com/auth/callback' } })

// on /auth/callback
const code = new URLSearchParams(location.search).get('code')
if (code) await tp.auth.exchangeCodeForSession(code)
```

The client keeps a PKCE verifier in storage between the two calls, so OAuth sign-in needs storage (the default `localStorage`, or `auth.storage`). Provider sign-ins fill empty `name` and `avatar_url` columns from the provider profile.

A signed-in user can connect more providers, and disconnect them:

```ts
await tp.auth.linkIdentity({ provider: 'google', redirectTo: 'https://app.example.com/auth/callback' })
// back on /auth/callback: exchangeCodeForSession(code), as above; it's the same user

await tp.auth.unlinkIdentity('google') // refused when it's their only way to sign in
```

An OAuth sign-in never joins an account that has a password, even with the same email: the user is sent back to `redirectTo` with `?error=account_exists`, signs in with their password, and calls `linkIdentity`. It joins an OAuth-only account with the same verified email only when the project's connection trusts provider emails (on by default for GitHub, Google and Discord). Other errors in the redirect: `identity_already_linked` (that provider account belongs to another user), `email_not_verified`, `access_denied`. OAuth-only users set a first password with `updateUser({ password })`, without `currentPassword`.

## Storage

```ts
const avatars = tp.storage.from('avatars')
const { data: { user } } = await tp.auth.getUser()

// upload into the user's own folder (replaces an existing file at the same path)
const { data, error } = await avatars.upload(`${user.id}/avatar.png`, file, { contentType: 'image/png' })

// download as a Blob
const { data: blob } = await avatars.download(`${user.id}/avatar.png`)

// a resized copy
const { data: thumb } = await avatars.download(`${user.id}/avatar.png`, { transform: { width: 128, format: 'webp' } })

// delete
await avatars.remove([`${user.id}/avatar.png`])

// list, at most 1000 at a time (management API: a service key lists any bucket, the anon key only public ones)
const { data: files } = await avatars.list('products/', { limit: 100, offset: 0 })
```

By default a signed-in user may only read and write files under their own folder, `${user.id}/...`; anything else is a `403`. A bucket can instead let any signed-in user (`authenticated`) or only the service key (`service`) read or write, and `public` buckets are readable by anyone with the URL. The anon key never uploads or deletes.

`upload` accepts a `Blob`/`File`, `ArrayBuffer`, typed array or string. The content type comes from `contentType`, the Blob's type, or is sniffed by the server. Buckets can cap the file size and the MIME types they accept, and limit each user's uploads per minute and files kept. Going too fast returns `429` with `error.retry_after` in seconds:

```ts
const { error } = await avatars.upload(`${user.id}/avatar.png`, file)
if (error?.status === 429) setTimeout(retry, error.retry_after! * 1000)
```

### Public URLs and transforms

Files in public buckets are readable without a key:

```ts
const { data } = avatars.getPublicUrl('users/42.png')
// https://.../storage/v1/<ref>/object/avatars/users/42.png

const { data: thumb } = avatars.getPublicUrl('users/42.png', {
  transform: { width: 256, height: 256, fit: 'cover', format: 'webp', quality: 80 },
})
// https://.../storage/v1/<ref>/render/avatars/users/42.png?width=256&height=256&format=webp&quality=80&fit=cover
```

| Option | Values |
| --- | --- |
| `width`, `height` | pixels; leave one out to keep the aspect ratio |
| `format` | `webp`, `jpeg`, `png` (default: the source format) |
| `quality` | 1-100 (default 80) |
| `fit` | `cover` (default), `contain`, `fill` |

Rendered variants are cached on the server. `getPublicUrl` builds a URL without a request; for private buckets use `download`, which sends your key.

### Buckets

Bucket management goes through the management API and needs a service key. `read_access` is `public`, `authenticated`, `owner` (default) or `service`; `write_access` is `owner` (default), `authenticated` or `service`. Limits (`null` restores the default, `0` removes it): `file_size_limit` 50 MB, `user_uploads_per_minute` 60, `bucket_uploads_per_minute` 1000, `max_objects_per_user` 1000, `max_bytes_per_user` none.

```ts
await tp.storage.createBucket('avatars', { read_access: 'public', write_access: 'owner', file_size_limit: 5_000_000, allowed_mime_types: ['image/*'] })
await tp.storage.updateBucket('avatars', { read_access: 'authenticated', user_uploads_per_minute: 10 })
await tp.storage.listBuckets()
await tp.storage.deleteBucket('avatars')
```

## Functions

```ts
const { data, error } = await tp.functions.invoke('hello', { body: { name: 'Ada' } })
```

| Option | |
| --- | --- |
| `body` | objects are sent as JSON; strings, Blobs, FormData and ArrayBuffers as they are |
| `method` | default `POST` |
| `headers` | extra headers |
| `query` | query parameters |

The slug may include a sub-path, which the function sees as `req.Path`: `tp.functions.invoke('orders/42', { method: 'GET' })`. JSON responses are parsed, text responses come back as strings, anything else as a Blob. A `tidepool.Reject(403, "...")` in the function arrives as `error` with status 403.

## Realtime

One WebSocket per client carries every channel. A channel bundles row-change subscriptions, broadcast messages and presence under a name.

```ts
const channel = tp
  .channel('room1')
  .on('change', { table: 'todos', event: 'INSERT' }, (change) => {
    console.log('new todo', change.record)
  })
  .on('change', { table: 'todos', event: ['UPDATE', 'DELETE'], filter: 'list_id=eq.7' }, (change) => {
    console.log(change.type, change.old_record, '→', change.record)
  })
  .on('broadcast', { event: 'cursor' }, ({ payload }) => moveCursor(payload))
  .on('presence', (members) => renderAvatars(members))
  .subscribe((status, err) => {
    // 'SUBSCRIBED' | 'CHANNEL_ERROR' | 'CLOSED' | 'TIMED_OUT'
  })

channel.send({ event: 'cursor', payload: { x: 10, y: 20 } })
channel.track({ name: 'Ada', color: '#3ecf8e' })
channel.untrack()

tp.removeChannel(channel)
```

### Row changes

`table` is a table name or `'*'`. `event` is `INSERT`, `UPDATE`, `DELETE`, `SCHEMA` (DDL on any table), `'*'` (the three row events) or a list. `filter` is one `column=op.value` condition with `eq`, `neq`, `gt`, `gte`, `lt`, `lte` or `in.(a,b)`; it matches the new or the old row. The callback receives:

```ts
interface Change {
  project: string
  table: string
  type: 'INSERT' | 'UPDATE' | 'DELETE' | 'SCHEMA'
  record: Row | null       // the row after the change
  old_record: Row | null   // the row before (updates and deletes)
  count: number
  source: string           // rest, mcp, dashboard, function, sql, ddl
  commit_timestamp: string
}
```

Changes made with raw SQL are published too, as one change per statement with `source: 'sql'`, `count` set and no record.

### Broadcast and presence

Broadcast messages go to every other client on the channel; use `event: '*'` to receive all of them. Presence callbacks receive the full member list (`[{ id, presence }]`) every time someone joins, leaves or calls `track()`. Leaving happens on `removeChannel` or when the socket closes.

### Connection

The socket opens when the first channel subscribes and closes when the last one is removed. The client pings every 25 seconds and treats a missing `pong` as a dead connection. After a drop it reconnects with exponential backoff (1 s, 2 s, 4 s ... up to 30 s, with jitter) and resubscribes every channel. Messages you `send()` while disconnected are queued.

```ts
const off = tp.realtime.onConnectionChange((state) => {
  // 'idle' | 'connecting' | 'open' | 'closed'
})
tp.realtime.onMessage((message, direction) => console.debug(direction, message)) // protocol log
tp.getChannels()
tp.removeAllChannels()
```

Signing in or out reconnects the socket with the new token; a refreshed token is sent over the open socket instead. If the server closes the socket because the token expired (code 4001), the client refreshes the session and reconnects. In Node versions without a global WebSocket, pass one: `realtime: { WebSocket: (await import('ws')).default }`.

## TypeScript

Describe your rows once and pass them as generics:

```ts
interface Todo {
  id: number
  title: string
  done: boolean
  created_at: string
}

const todos = tp.from<Todo>('todos')
const { data } = await todos.select().eq('done', false)   // Todo[] | null
await todos.insert({ title: 'typed' })                      // Partial<Todo>

const { data: one } = await tp.from<Todo>('todos').select().eq('id', 1).single() // Todo | null

tp.channel('t').on<Todo>('change', { table: 'todos' }, (c) => c.record?.title)
```

Exported types include `Result`, `TidepoolError`, `Row`, `Change`, `Session`, `User`, `SqlResult`, `TransformOptions`, `Bucket`, `StorageObject`, `PresenceMember` and `ClientOptions`.

## Development

The client lives in the Tidepool repo and always matches the server it ships with: there are no separate releases or changelog. Build it from the repo root:

```bash
npm run build:sdk   # from the Tidepool repo root: tsc → dist/, then copies to public/sdk/
npx vp test run     # unit tests (mocked fetch and WebSocket)
```

The package is a single source file, `src/index.ts`. `npm run build` inside this folder emits `dist/index.js` (ESM) and `dist/index.d.ts`. The Tidepool build copies both to `public/sdk/tidepool.js` and `public/sdk/tidepool.d.ts`, which every install serves.
