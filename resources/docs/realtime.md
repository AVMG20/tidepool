# Realtime

Every project has a WebSocket that pushes committed row changes and relays broadcast messages and presence between clients. Connect with a key or user token that has the `realtime` scope.

## Listening to changes

Subscribe to a table with an event: `INSERT`, `UPDATE`, `DELETE`, `'*'` for all three, or a list.

```ts
const channel = tp
  .channel('todos-feed')
  .on('change', { table: 'todos', event: '*' }, (change) => {
    if (change.type === 'INSERT') addTodo(change.record)
    if (change.type === 'UPDATE') replaceTodo(change.record)
    if (change.type === 'DELETE') removeTodo(change.old_record)
  })
  .subscribe((status) => console.log(status))
```

The status callback gets `SUBSCRIBED` once the server confirms. Use `table: '*'` for every table.

## Filtering changes

A filter is one `column=op.value` condition with `eq`, `neq`, `gt`, `gte`, `lt`, `lte` or `in.(a,b)`. It matches when the new or the old row passes, so you also hear about rows leaving the filter.

```ts
tp.channel('list-7')
  .on('change', { table: 'todos', event: ['INSERT', 'UPDATE'], filter: 'list_id=eq.7' }, onChange)
  .subscribe()
```

## Read scope

Clients (the anon key and signed-in users) only receive changes of rows they may read, under the table's [owner column and `before_select` hooks](/docs/hooks#scoping-reads). The scope is worked out once per subscription, when you subscribe (and again when the connection signs in as someone else); a read hook that rejects refuses the subscription with an `error`.

When an update moves a row out of the user's scope, the change still arrives, with `record: null`, so you can drop the row without seeing its new values:

```ts
.on('change', { table: 'todos', event: 'UPDATE' }, (change) => {
  if (change.record === null) removeTodo(change.old_record)
  else replaceTodo(change.record)
})
```

A row that moves into the scope arrives with `old_record: null`.

## The change payload

```json
{
  "project": "abcdefghijklmnopqrst",
  "table": "todos",
  "type": "UPDATE",
  "record": { "id": 1, "title": "Ship it", "done": true },
  "old_record": { "id": 1, "title": "Ship it", "done": false },
  "count": 1,
  "source": "rest",
  "commit_timestamp": "2026-12-21T10:00:00.123Z"
}
```

`source` is `rest`, `mcp`, `dashboard`, `function`, `sql` or `ddl`. A raw SQL statement publishes one change for the whole statement, with no `record` and the affected rows in `count`; refetch when you see one.

## Listening to schema changes

The `SCHEMA` event fires when tables are created, altered or dropped.

```ts
tp.channel('schema')
  .on('change', { table: '*', event: 'SCHEMA' }, () => reloadSchema())
  .subscribe()
```

## Broadcasting messages

Broadcast sends ephemeral messages to everyone else on a channel. Nothing is stored.

```ts
const room = tp
  .channel('room:42')
  .on('broadcast', { event: 'cursor' }, ({ payload }) => drawCursor(payload))
  .subscribe()

room.send({ event: 'cursor', payload: { x: 120, y: 80 } })
```

Use `{ event: '*' }` to receive every event on the channel.

## Tracking presence

`track()` attaches your state to the channel, and every member receives the full list whenever it changes.

```ts
const room = tp
  .channel('room:42')
  .on('presence', (members) => renderAvatars(members.map((m) => m.presence)))
  .subscribe()

room.track({ name: 'Ada', color: '#3ecf8e' })
```

A member leaves on `untrack()`, `removeChannel()` or disconnect.

## Unsubscribing

```ts
tp.removeChannel(channel)
```

The socket closes when the last channel is removed.

## Connection handling

The client uses one socket for all channels, pings every 25 seconds, reconnects with backoff (1 s up to 30 s) and resubscribes everything.

A socket opened with a user's token lives as long as that token. When the JS client refreshes the session it sends the new token over the open socket, so the connection stays up. Without a fresh token the server closes the socket when the token expires, with code `4001`; the client then refreshes and reconnects.

```ts
tp.realtime.onConnectionChange((state) => setOnline(state === 'open'))
```

## Limits

| Limit | Value |
| --- | --- |
| Change subscriptions per connection | 100 |
| Channels joined per connection | 20 |
| Message size | 64 KB |

Clients only get the changes their [read scope](#read-scope) allows. A table with no owner column and no `before_select` hook sends every change to any client with `realtime`, so don't stream such tables to browsers if they hold secrets.

## Using the protocol directly

Connect to `/realtime/v1/<ref>?apikey=<key-or-token>` and exchange JSON messages.

```bash
websocat 'wss://your-tidepool.example.com/realtime/v1/<ref>?apikey=tp_anon_...'
{"type":"subscribe","id":"s1","table":"todos","events":["INSERT","UPDATE","DELETE"]}
```

Client messages:

```json
{"type": "subscribe", "id": "s1", "table": "posts", "events": ["INSERT"], "filter": "author_id=eq.7"}
{"type": "unsubscribe", "id": "s1"}
{"type": "join", "channel": "room1", "presence": {"name": "Ada"}}
{"type": "leave", "channel": "room1"}
{"type": "broadcast", "channel": "room1", "event": "cursor", "payload": {"x": 1}}
{"type": "ping"}
{"type": "access_token", "id": "t1", "access_token": "<fresh JWT for the same user>"}
```

Server messages:

```json
{"type": "ack", "id": "s1"}
{"type": "change", "id": "s1", "change": {"table": "posts", "type": "INSERT", "record": {}}}
{"type": "broadcast", "channel": "room1", "event": "cursor", "payload": {"x": 1}}
{"type": "presence", "channel": "room1", "members": [{"id": "k3j2", "presence": {"name": "Ada"}}]}
{"type": "error", "id": "s1", "message": "unknown event \"CREATE\""}
{"type": "pong"}
```

A connection opened with a JWT closes when the JWT expires: the server sends `{"type": "error", "message": "the access token expired: ..."}` and closes with code `4001` (`token expired`). Send `access_token` with a fresh JWT of the same user before then to keep it open (the server acks it); refresh and reconnect after a 4001. Connections opened with an API key don't expire.

`events` defaults to the three row events, and `"*"` adds `SCHEMA`. `join` without `presence` joins for broadcasts only.
