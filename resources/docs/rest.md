# REST API

Every table and view gets a PostgREST-style API at `/rest/v1/<ref>/<table>`. The [JS client](/docs/js-client) is a thin layer over it, so anything it does works with curl too.

## Authenticating requests

Send a key or a user's access token as a Bearer token. Reads need `data:read`, writes need `data:write`.

```bash
curl https://your-tidepool.example.com/rest/v1/<ref>/todos \
  -H "Authorization: Bearer tp_anon_..."
```

An `apikey` header or `?apikey=` query parameter works too. The anon key can only read; a signed-in user's token can also write.

## Selecting rows

`GET` the table. `select` picks columns, and the response is a JSON array.

```bash
curl 'https://your-tidepool.example.com/rest/v1/<ref>/todos?select=id,title' \
  -H "Authorization: Bearer tp_anon_..."
```

```json
[{ "id": 1, "title": "Ship it" }, { "id": 3, "title": "Write docs" }]
```

Values come back typed: booleans as `true`/`false`, JSON columns as JSON, vectors as arrays, datetimes as RFC 3339 strings.

## Filtering

A filter is `column=operator.value`. Filters combine with AND, and a column may appear twice.

```bash
curl 'https://your-tidepool.example.com/rest/v1/<ref>/people?age=gte.18&age=lt.65&status=in.(active,trial)' \
  -H "Authorization: Bearer tp_anon_..."
```

| Operator | Example |
| --- | --- |
| `eq`, `neq` | `status=eq.published` |
| `gt`, `gte`, `lt`, `lte` | `price=gte.10` |
| `like`, `ilike` | `title=ilike.%25turso%25` |
| `is` | `deleted_at=is.null`, `done=is.true` |
| `in` | `id=in.(1,2,3)` |
| `not.` prefix | `id=not.in.(1,2)` |

URL-encode `%` as `%25`. Inside `in.(…)`, wrap values that contain commas in double quotes: `tag=in.("a,b",c)`.

## Related rows

`select` follows foreign keys, so one request can return a post with its comments. Name the table, with the columns you want in parentheses:

```bash
curl 'https://your-tidepool.example.com/rest/v1/<ref>/posts?select=id,title,comments(id,body)' \
  -H "Authorization: Bearer tp_anon_..."
```

```json
[{ "id": 1, "title": "Low tide", "comments": [{ "id": 7, "body": "Lovely" }] }]
```

It works in both directions, up to three levels deep:

| `select=` | Result |
| --- | --- |
| `title,comments(id,body)` | each post with a list of comments |
| `body,posts(title)` | each comment with its post, one object or `null` |
| `body,post:posts(title)` | the same, returned as `post` |
| `title,tags(name)` | many-to-many, through a table with a foreign key to both |
| `title,comments(count)` | `"comments": [{ "count": 3 }]` |
| `title,comments(body,profiles(name))` | comments, each with its author's profile |
| `*,comments(*)` | every column of both |

When two foreign keys link the tables, pick one by its column: `author:people!author_id(name),editor:people!editor_id(name)`. The error names your options. For many-to-many, pick the link table: `tags!post_tags(name)`. For a table that references itself, the table name gives the children and the column gives the parent: `comments(id),parent:parent_id(id)`.

Put the name in front to filter, sort or limit the related rows of each row:

| Parameter | Meaning |
| --- | --- |
| `comments.approved=is.true` | only approved comments; posts without any stay |
| `comments.order=created_at.desc` | newest comments first |
| `comments.limit=3`, `comments.offset=3` | three comments per post, then the next three |
| `select=title,comments!inner(id)` | only posts with a comment that matches the filters |
| `comments=is.null` | only posts without comments that match |

`comments` has to be in `select`. With `profiles` nested inside it, write `comments.profiles.name=eq.Ada`.

Every table keeps its own rules: clients never get [hidden columns](#column-access-hidden-and-read-only-fields), or rows outside their [read scope](/docs/hooks#scoping-reads), and a `before_select` hook that denies one of the tables denies the request. End users only see their own row in `users`, so keep public names in a table of their own, such as `profiles`.

A response holds at most 10,000 related rows, or 20 MB of them, and a `select` at most 10 related tables. Foreign keys of more than one column can't be followed. An index on the foreign key column keeps large tables fast.

Inserts, updates and deletes take `select` too, for what they return. The filters and limits on related rows only work on reads. A key needs `data:read` to select related rows, and a delete reads them after the rows are gone.

## Ordering and paging

`order` takes comma-separated columns with an optional `.desc`. `limit` defaults to 100 and is capped at 1000.

```bash
curl 'https://your-tidepool.example.com/rest/v1/<ref>/todos?order=done,created_at.desc&limit=20&offset=40' \
  -H "Authorization: Bearer tp_anon_..."
```

## Counting rows

Add `count=exact` (or send `Prefer: count=exact`) to get the total number of matches in the response headers.

```bash
curl -i 'https://your-tidepool.example.com/rest/v1/<ref>/todos?done=eq.false&limit=10&count=exact' \
  -H "Authorization: Bearer tp_anon_..."
```

```
X-Total-Count: 57
Content-Range: 0-9/57
```

## Inserting rows

`POST` an object or an array. The response is `201` with the stored rows, including ids and defaults.

```bash
curl -X POST https://your-tidepool.example.com/rest/v1/<ref>/todos \
  -H "Authorization: Bearer <user-token-or-service-key>" \
  -H "Content-Type: application/json" \
  -d '[{"title": "Write docs"}, {"title": "Ship it", "done": true}]'
```

All rows go in one transaction: if one fails, none are stored.

## Updating rows

`PATCH` with filters and a JSON object. The response is the updated rows.

```bash
curl -X PATCH 'https://your-tidepool.example.com/rest/v1/<ref>/todos?id=eq.1' \
  -H "Authorization: Bearer <user-token-or-service-key>" \
  -H "Content-Type: application/json" \
  -d '{"done": true}'
```

## Deleting rows

`DELETE` with filters. The response is the deleted rows.

```bash
curl -X DELETE 'https://your-tidepool.example.com/rest/v1/<ref>/todos?id=in.(1,2)' \
  -H "Authorization: Bearer <user-token-or-service-key>"
```

Updates and deletes touch every matching row, so always send a filter. `limit`, `offset` and `order` don't apply here and return `400`.

## Vector search

Tables with a `vector(n)` column support nearest-neighbour search. Rows come back closest first, each with `_distance`.

```bash
curl -X POST 'https://your-tidepool.example.com/rest/v1/<ref>/documents/nearest?lang=eq.en' \
  -H "Authorization: Bearer tp_anon_..." \
  -H "Content-Type: application/json" \
  -d '{"column": "embedding", "vector": [0.12, -0.4, 0.9], "k": 5, "metric": "cosine", "select": "id,title"}'
```

A `GET` with the same fields as query parameters works for short vectors: `?column=embedding&vector=[0.12,-0.4,0.9]&k=5`. `metric` is `cosine` (default), `l2` or `dot`.

To store a vector, insert it as a JSON array of numbers with the column's dimensions.

## Column access: hidden and read-only fields

Two per-column flags decide what clients may see and set. They apply to anon keys and signed-in users; the service role, the dashboard and [hooks](/docs/functions#setting-read-only-fields-in-a-hook) are not limited by them.

| Flag | Clients with an anon key or user token |
| --- | --- |
| `hidden` | Never see the column. It is left out of every response, and filtering or ordering on it behaves as if the column doesn't exist. |
| `read_only` | Can read the column but not set it. A request that sends it fails and nothing is written. |

Toggle them in the table editor (column menu, or the "API access" section of the column sheet), or with the management API. Changing only these flags doesn't rebuild the table.

```bash
curl -X PATCH https://your-tidepool.example.com/api/v1/projects/<ref>/tables/posts/columns/slug \
  -H "Authorization: Bearer $TIDEPOOL_SERVICE_KEY" \
  -H "Content-Type: application/json" \
  -d '{"read_only": true}'
```

You can also set them when you create a column, as part of the column definition:

```json
{ "name": "internal_notes", "type": "text", "hidden": true }
```

## Read scope: only your own rows

Without a read scope, a client can read every row of a table. Mark the column that holds the user's id as the table's **owner** and each signed-in user only sees their own rows:

```bash
curl -X PATCH https://your-tidepool.example.com/api/v1/projects/<ref>/tables/todos/columns/user_id \
  -H "Authorization: Bearer $TIDEPOOL_SERVICE_KEY" \
  -H "Content-Type: application/json" \
  -d '{"owner": true}'
```

```ts
await tp.from('todos').insert({ title: 'Ship it' })  // user_id is set to the signed-in user
const { data } = await tp.from('todos').select()     // only this user's todos
await tp.from('todos').delete().eq('id', 42)         // [] if todo 42 is someone else's
```

| Client | Owner column |
| --- | --- |
| signed-in user | inserts get their id; reads, counts, `nearest`, updates and deletes only reach their rows; sending the column fails with `read_only_column` |
| anon key | reads nothing; writes answer `401` |
| service role, dashboard, MCP, functions | everything, and they set the column themselves |

A table has at most one owner column, of type `text` or `uuid`. For other rules, such as "public or yours", write a [`before_select` hook](/docs/hooks#scoping-reads); it stacks with the owner column.

## Validation rules

Give a column Laravel-style rules and every insert and update checks them, whoever writes: anon keys, users, the service role, MCP and functions. They run after before hooks, so a hook can fill in a value first. Raw SQL skips them.

Set them in the table editor (the "Validation" section of the column sheet) or with the management API. Sending only `rules` doesn't rebuild the table.

```bash
curl -X PATCH https://your-tidepool.example.com/api/v1/projects/<ref>/tables/users/columns/email \
  -H "Authorization: Bearer $TIDEPOOL_SERVICE_KEY" \
  -H "Content-Type: application/json" \
  -d '{"rules": ["required", "email", "max:255", "unique"]}'
```

A write that breaks a rule fails with a 422 and the messages per column. In a bulk insert, `row` is the index of the failing record.

```js
const { error } = await tp.from('users').insert({ email: 'not-an-email' })
// error.code   → 'validation_failed'
// error.fields → { email: ['The email field must be a valid email address.'] }
```

```json
{
  "error": {
    "code": "validation_failed",
    "message": "The email field must be a valid email address.",
    "fields": { "email": ["The email field must be a valid email address."] }
  }
}
```

On an update, only the columns you send are checked, except `required`, which applies to the row as it will be stored.

| Rule | Passes when the value… |
| --- | --- |
| `required` | is present and not empty |
| `nullable` | is NULL (the other rules are skipped) |
| `string`, `integer`, `numeric`, `boolean`, `array`, `json`, `date` | has that type (`json` is a JSON string, `date` a date or datetime string) |
| `email`, `url`, `uuid` | is a valid email address, URL or UUID |
| `alpha`, `alpha_num`, `alpha_dash` | has only letters; letters and digits; or also `-` and `_` |
| `lowercase`, `uppercase` | is all lower or upper case |
| `min:N`, `max:N`, `size:N`, `between:A,B` | has that size: characters for strings, items for arrays, the value for numbers |
| `gt:N`, `gte:N`, `lt:N`, `lte:N` | compares that way with N |
| `regex:/pattern/flags` | matches the pattern (flags `i`, `m`, `s`) |
| `in:a,b`, `not_in:a,b` | is (or isn't) one of the values |
| `starts_with:a,b`, `ends_with:a,b` | starts or ends with one of the values |
| `exists:table,column` | matches a row in another table (column defaults to the column's own name) |
| `unique` | no other row has the same value |

A slug column that a hook fills in, and a status with a fixed set of values:

```json
[
  { "name": "slug", "type": "text", "read_only": true, "rules": ["required", "alpha_dash", "max:80", "unique"] },
  { "name": "status", "type": "text", "default": "draft", "rules": ["in:draft,published,archived"] }
]
```

## Handling errors

Errors share one shape. Hook rejections use the status and message the hook chose.

```json
{ "error": { "code": "rejected", "message": "comments can only be added to public posts" } }
```

| Status | When |
| --- | --- |
| 400 | bad filter, unknown column, malformed JSON |
| 401 | missing, expired or invalid key |
| 403 | the key lacks the scope |
| 404 | unknown table or project |
| 409 | unique constraint violation |
| 422 | a validation rule failed (`validation_failed`, with `fields`), or a hook rejected the write (or any status it chose) |
| 507 | the owner's storage quota is used up (`quota_exceeded`) |

## Getting the OpenAPI document

`GET /rest/v1/<ref>/` returns an OpenAPI 3.1 document generated from the live schema. The management API also serves it as YAML, plus an `llms.txt` guide for agents.

```bash
curl https://your-tidepool.example.com/rest/v1/<ref>/ -H "Authorization: Bearer tp_anon_..."

curl https://your-tidepool.example.com/api/v1/projects/<ref>/openapi.yaml -H "Authorization: Bearer tp_sk_..."
curl https://your-tidepool.example.com/api/v1/projects/<ref>/llms.txt -H "Authorization: Bearer tp_sk_..."
```
