# JS client

The JS client is a small TypeScript client for one project, with no runtime dependencies. It runs in browsers, Node 18+, Deno, Bun and edge runtimes, and its API follows supabase-js.

## Installing the client

Every install serves the client as one ES module with its types. Download both next to your code:

```bash
curl -O https://your-tidepool.example.com/sdk/tidepool.js -O https://your-tidepool.example.com/sdk/tidepool.d.ts
```

Download them again after upgrading Tidepool. In a browser, Deno or an edge runtime you can also import it straight from the server:

```ts
import { createClient } from 'https://your-tidepool.example.com/sdk/tidepool.js'
```

## Creating a client

Pass the install URL, the project ref and a key: the anon key in browsers, a service key on servers.

```ts
import { createClient } from './tidepool.js'

const tp = createClient('https://your-tidepool.example.com', '<ref>', 'tp_anon_...')
```

The fourth argument takes options:

```ts
const tp = createClient(url, ref, key, {
  headers: { 'X-App-Version': '1.4.0' },
  fetch: customFetch,
  auth: { persistSession: true, storageKey: 'tidepool.auth.<ref>', storage: localStorage },
  realtime: { WebSocket: WS, heartbeatIntervalMs: 25000, maxReconnectDelayMs: 30000 },
})
```

Requests send `Authorization: Bearer` with the signed-in user's token, or the key when nobody is signed in. Swap the key later with `tp.setKey(key)`.

## Handling errors

Every method resolves to `{ data, error, count, status }` and never throws for HTTP or network errors. Check `error` first; TypeScript then narrows `data`.

```ts
const { data, error } = await tp.from('todos').select()

if (error) {
  console.error(error.code, error.message, error.status)
  return
}
```

`error.code` is a string such as `not_found`, `forbidden`, `rejected` (a hook said no) or `network_error` (status `0`).

When a write breaks a column's [validation rules](/docs/rest#validation-rules), `error.code` is `validation_failed` and `error.fields` holds the messages per column:

```js
const { error } = await tp.from('users').insert({ email: 'nope' })
if (error?.code === 'validation_failed') console.log(error.fields.email)
```

## Selecting rows

`select()` takes a comma-separated column list, or nothing for all columns. Queries are sent when you `await` them.

```ts
const { data } = await tp.from('todos').select('id,title,done')
```

Integers beyond 2^53, which a JavaScript number would round, come back as strings of digits. Send them as strings too.

## Filtering

Chain filters; they combine with AND.

```ts
await tp.from('people').select().gte('age', 18).lt('age', 65)
await tp.from('posts').select().eq('status', 'published').ilike('title', '%turso%')
await tp.from('posts').select().in('id', [1, 2, 3])
await tp.from('posts').select().is('deleted_at', null)
await tp.from('posts').select().not('status', 'eq', 'draft')
```

The filters are `eq`, `neq`, `gt`, `gte`, `lt`, `lte`, `like`, `ilike`, `is`, `in` and `not(column, op, value)`. Use `%` as the wildcard in `like` and `ilike`.

## Related rows

Name a table linked by a foreign key inside `select()`, in either direction:

```ts
const { data: posts } = await tp.from('posts').select('id, title, comments(id, body)')
// [{ id: 1, title: 'Low tide', comments: [{ id: 7, body: 'Lovely' }] }]

const { data: comment } = await tp.from('comments')
  .select('body, post:posts(id, title)')
  .eq('id', 7)
  .single()
// { body: 'Lovely', post: { id: 1, title: 'Low tide' } }
```

Filter, sort and limit the related rows of each row:

```ts
// the latest 3 approved comments per post
await tp.from('posts').select('title, comments(body)')
  .eq('comments.approved', true)
  .order('created_at', { ascending: false, referencedTable: 'comments' })
  .limit(3, { referencedTable: 'comments' })

await tp.from('posts').select('title, comments(count)')                       // comments: [{ count: 3 }]
await tp.from('posts').select('title, tags(name)')                            // many-to-many
await tp.from('posts').select('title, tags!inner(name)').eq('tags.name', 'go') // only posts tagged go
await tp.from('posts').select('title, comments(id)').is('comments', null)     // only posts without comments
```

[Related rows](/docs/rest#related-rows) in the REST docs covers nesting, picking between foreign keys, access rules and limits.

## Ordering and paging

Call `order()` once per sort key. `limit()` defaults to 100 and is capped at 1000.

```ts
await tp.from('todos').select()
  .order('done')
  .order('created_at', { ascending: false })
  .range(0, 24)
```

`range(from, to)` is inclusive. `limit(n)` and `offset(n)` work too.

## Counting rows

Pass `{ count: 'exact' }` to get the number of matching rows in `count`. Add `head: true` when you only need the number.

```ts
const { data, count } = await tp.from('todos').select('*', { count: 'exact' }).range(0, 24)

const { count: open } = await tp.from('todos').select('*', { count: 'exact', head: true }).eq('done', false)
```

## Fetching one row

`single()` resolves to one object and fails when zero or several rows match. `maybeSingle()` resolves to `null` when nothing matches.

```ts
const { data: todo } = await tp.from('todos').select().eq('id', 42).single()

const { data: maybe } = await tp.from('todos').select().eq('slug', 'launch').maybeSingle()
```

## Inserting rows

`insert()` takes an object or an array and resolves to the stored rows, with ids and defaults filled in.

```ts
const { data } = await tp.from('todos').insert({ title: 'Ship it' })

await tp.from('todos').insert([{ title: 'Write docs' }, { title: 'Tag release' }])
```

JSON columns take objects, boolean columns take `true` or `false`, and vector columns take arrays of numbers.

## Updating rows

`update()` changes every row that matches the filters and resolves to the updated rows.

```ts
await tp.from('todos').update({ done: true }).eq('id', 1)
```

## Deleting rows

`delete()` removes every row that matches the filters and resolves to the deleted rows.

```ts
await tp.from('todos').delete().in('id', [1, 2])
```

## Vector search

`nearest()` finds the rows closest to a vector in an `F32_BLOB(n)` column. Each row comes back with a `_distance`.

```ts
const { data } = await tp
  .from('documents')
  .nearest('embedding', queryVector, { k: 5, metric: 'cosine' })
  .select('id,title')
  .eq('lang', 'en')
```

`metric` is `cosine` (default), `l2` or `dot`, and `k` defaults to 10.

## Running SQL

`sql()` runs one or more statements and resolves to one result per statement. It needs the `sql` scope, so only use it with a service key on a server.

```ts
const { data: results } = await tp.sql('select count(*) as n from todos')
results?.[0]?.rows // [[12]]

await tp.sql('update todos set done = ? where id = ?', [true, 1])
```

Parameters work with a single statement. On failure, `error.statement_index` points at the failing statement.

## Signing users up and in

`signUp()` creates a user and signs them in. `signInWithPassword()` signs in an existing user.

```ts
await tp.auth.signUp({
  email: 'ada@example.com',
  password: 'correct horse',
  options: { data: { name: 'Ada' } }, // columns of the users table
})

await tp.auth.signInWithPassword({ email: 'ada@example.com', password: 'correct horse' })
```

`data` fills the user's row in the project's [`users` table](/docs/auth#users-and-profiles). Keys that aren't columns, or that users may not set (such as a read-only `role`), return an error and no user is created.

From then on every request, including the realtime socket, uses the user's token. In browsers the session is kept in `localStorage`, and the user stays signed in across visits until they go 30 days without one.

## Reading the session

`getUser()` asks the server; `getSession()` reads the local session (and refreshes it first if its access token has expired).

```ts
const { data: { user } } = await tp.auth.getUser()
const { data: { session } } = await tp.auth.getSession()

await tp.auth.signOut()                      // this device
await tp.auth.signOut({ scope: 'global' })   // every device
```

## Profiles

The user object carries their `users` row: `name`, `avatar_url` and every column you add (hidden ones excepted), plus `has_password`, `email_confirmed_at` and `identities`. `updateUser({ data })` changes the row with the same checks as a REST update and keeps the session.

```ts
const { data: { user } } = await tp.auth.getUser()
console.log(user.name, user.avatar_url)

const { error } = await tp.auth.updateUser({ data: { name: 'Ada Lovelace' } })
// error.code === 'read_only_column' for columns users can't set, such as role

await tp.auth.linkIdentity({ provider: 'google', redirectTo: location.origin + '/auth/callback' }) // connect a provider
await tp.auth.unlinkIdentity('google')
```

See [Linking providers](/docs/auth#linking-providers) for how accounts with the same email are handled.

## Staying signed in

Access tokens last an hour. The client refreshes the session a minute before that, when a page loads with an expired token, and once after a request is refused with 401, then retries it. Open tabs share the session through `localStorage` and take turns, so only one of them calls the server. The realtime socket gets the new token without reconnecting.

The session only ends when the server refuses a refresh: after 30 days without one, after a sign-out on another device, a password change, or an admin signing the user out. The client then emits `TOKEN_EXPIRED` and `SIGNED_OUT`. Network errors keep the session and retry.

```ts
await tp.auth.refreshSession()                                                  // refresh now
await tp.auth.updateUser({ password: 'new password', currentPassword: 'old one' }) // signs out other devices
await tp.auth.updateUser({ password: 'first password' })                         // OAuth-only users: no current password
await tp.auth.setSession(accessToken, refreshToken)                             // tokens from your server
```

## Listening to auth changes

The callback fires right away with `INITIAL_SESSION` (after refreshing an expired session), then on `SIGNED_IN`, `TOKEN_REFRESHED`, `USER_UPDATED`, `SIGNED_OUT` and `TOKEN_EXPIRED`.

```ts
const { data: { subscription } } = tp.auth.onAuthStateChange((event, session) => {
  if (event === 'SIGNED_OUT') showLogin()
})

subscription.unsubscribe()
```

## Uploading files

`upload()` takes a File, Blob, ArrayBuffer, typed array or string, and replaces any file at the same path.

```ts
const { data, error } = await tp.storage.from('avatars').upload(`${user.id}/avatar.png`, file)
```

By default a bucket only lets signed-in users write (and read) under their own folder, `${user.id}/...`. Too many uploads in a minute fail with status `429` and `error.retry_after` in seconds. See [who can read and write](/docs/storage#who-can-read-and-write) for the other rules and the limits.

## Downloading and removing files

```ts
const avatars = tp.storage.from('avatars')

const { data: blob } = await avatars.download('users/42.png')
const { data: thumb } = await avatars.download('users/42.png', { transform: { width: 128, format: 'webp' } })

await avatars.remove(['users/42.png'])
```

`list(prefix)` and the bucket methods (`listBuckets`, `createBucket`, `updateBucket`, `deleteBucket`) use the management API. A service key can call them all; the anon key can only call `listBuckets` and `list` the files of `public` buckets.

## Public and resized URLs

`getPublicUrl()` builds a URL without a request. Add `transform` to point it at the image renderer.

```ts
const { data } = tp.storage.from('avatars').getPublicUrl('users/42.png', {
  transform: { width: 256, height: 256, fit: 'cover', format: 'webp', quality: 80 },
})

data.publicUrl
```

Only public buckets are readable without a key. See [Storage & image transforms](/docs/storage).

## Invoking functions

`invoke()` calls a Go function. Objects are sent as JSON, and JSON responses are parsed.

```ts
const { data, error } = await tp.functions.invoke('subscribe', { body: { email: 'ada@example.com' } })

await tp.functions.invoke('orders/42', { method: 'GET', query: { expand: 'items' } })
```

A `tidepool.Reject(403, "…")` in the function arrives as `error` with status 403.

## Listening to row changes

A channel bundles subscriptions under a name. `event` is `INSERT`, `UPDATE`, `DELETE`, `SCHEMA`, `'*'` or a list.

```ts
const channel = tp
  .channel('todos-feed')
  .on('change', { table: 'todos', event: 'INSERT' }, (change) => addTodo(change.record))
  .on('change', { table: 'todos', event: ['UPDATE', 'DELETE'], filter: 'list_id=eq.7' }, refresh)
  .subscribe((status) => console.log(status))
```

The status callback receives `SUBSCRIBED`, `CHANNEL_ERROR`, `CLOSED` or `TIMED_OUT`.

## Broadcast and presence

`send()` delivers a message to everyone else on the channel. `track()` shares your state, and every member gets the full list.

```ts
const room = tp
  .channel('room:42')
  .on('broadcast', { event: 'cursor' }, ({ payload }) => drawCursor(payload))
  .on('presence', (members) => renderAvatars(members.map((m) => m.presence)))
  .subscribe()

room.send({ event: 'cursor', payload: { x: 10, y: 20 } })
room.track({ name: 'Ada' })
```

## Cleaning up channels

```ts
tp.removeChannel(channel)
tp.removeAllChannels()
```

The client keeps one socket for all channels, pings every 25 seconds, and reconnects with backoff (up to 30 s) after a drop. Watch it with `tp.realtime.onConnectionChange((state) => …)`.

## TypeScript

Pass a row type to `from()` and `on()` to type the results.

```ts
interface Todo {
  id: number
  title: string
  done: boolean
}

const { data } = await tp.from<Todo>('todos').select().eq('done', false) // Todo[] | null

tp.channel('t').on<Todo>('change', { table: 'todos' }, (c) => c.record?.title)
```
