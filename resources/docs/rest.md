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

Updates and deletes touch every matching row, so always send a filter.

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
| 422 | a hook rejected the write (or any status it chose) |
| 507 | the owner's storage quota is used up (`quota_exceeded`) |

## Getting the OpenAPI document

`GET /rest/v1/<ref>/` returns an OpenAPI 3.1 document generated from the live schema. The management API also serves it as YAML, plus an `llms.txt` guide for agents.

```bash
curl https://your-tidepool.example.com/rest/v1/<ref>/ -H "Authorization: Bearer tp_anon_..."

curl https://your-tidepool.example.com/api/v1/projects/<ref>/openapi.yaml -H "Authorization: Bearer tp_sk_..."
curl https://your-tidepool.example.com/api/v1/projects/<ref>/llms.txt -H "Authorization: Bearer tp_sk_..."
```
