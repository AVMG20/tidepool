# Webhooks

A webhook POSTs a signed JSON event to your URL whenever a row changes in the tables it watches. Failed deliveries are retried and every attempt is logged.

## Creating a webhook

Use the **Webhooks** page or the management API (scope `webhooks:write`). The response includes a `secret` (`whsec_…`), shown once.

```bash
curl -X POST https://your-tidepool.example.com/api/v1/projects/<ref>/webhooks \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{
    "name": "orders to fulfilment",
    "url": "https://fulfilment.example.com/hooks/tidepool",
    "table": "orders",
    "events": ["INSERT", "UPDATE"],
    "headers": {"X-Team": "warehouse"}
  }'
```

`table` defaults to `"*"` (every table) and `events` to all three. Set `enabled: false` to pause a webhook.

## The payload

```json
{
  "type": "UPDATE",
  "table": "orders",
  "record": { "id": 1042, "status": "paid" },
  "old_record": { "id": 1042, "status": "pending" },
  "project": "abcdefghijklmnopqrst",
  "commit_timestamp": "2026-12-21T10:00:00.123Z"
}
```

`record` is null for deletes and `old_record` for inserts. A raw SQL statement sends one event with both null.

| Header | |
| --- | --- |
| `X-Tidepool-Event` | `INSERT`, `UPDATE` or `DELETE` |
| `X-Tidepool-Delivery` | a unique id; retries reuse it |
| `X-Tidepool-Signature` | `sha256=` and the hex HMAC-SHA256 of the raw body |

## Verifying signatures

Compute the HMAC over the raw body with the webhook secret and compare in constant time.

```js
import crypto from 'node:crypto'
import express from 'express'

const app = express()

app.post('/hooks/tidepool', express.raw({ type: 'application/json' }), (req, res) => {
  const expected = 'sha256=' + crypto.createHmac('sha256', process.env.TIDEPOOL_WEBHOOK_SECRET).update(req.body).digest('hex')
  const given = req.get('X-Tidepool-Signature') ?? ''
  if (given.length !== expected.length || !crypto.timingSafeEqual(Buffer.from(given), Buffer.from(expected))) {
    return res.status(401).send('bad signature')
  }

  const event = JSON.parse(req.body.toString('utf8'))
  res.sendStatus(204)
})
```

The same check in Go:

```go
func handleTidepool(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	mac := hmac.New(sha256.New, []byte(os.Getenv("TIDEPOOL_WEBHOOK_SECRET")))
	mac.Write(body)
	expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(expected), []byte(r.Header.Get("X-Tidepool-Signature"))) {
		http.Error(w, "bad signature", http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
```

## Retries

A delivery succeeds on a 2xx response within 10 seconds. Otherwise Tidepool retries after 5 and 30 seconds, for three attempts in total. Retries wait in memory, so a restart of the server drops them.

Retries keep the same `X-Tidepool-Delivery` id, so use it to drop duplicates. Deliveries aren't strictly ordered; compare `commit_timestamp` when order matters.

## Sending a test event

```bash
curl -X POST https://your-tidepool.example.com/api/v1/projects/<ref>/webhooks/<id>/test \
  -H "Authorization: Bearer tp_sk_..."
```

## Reading the delivery log

Each attempt is logged with its payload, status code, the start of the response, any error and the duration.

```bash
curl https://your-tidepool.example.com/api/v1/projects/<ref>/webhooks/<id>/deliveries \
  -H "Authorization: Bearer tp_sk_..."
```

## Management API

| Request | |
| --- | --- |
| `GET /api/v1/projects/<ref>/webhooks` | list |
| `POST /api/v1/projects/<ref>/webhooks` | create; returns the secret once |
| `PATCH …/webhooks/<id>` | change any field |
| `DELETE …/webhooks/<id>` | delete with its log |
| `GET …/webhooks/<id>/deliveries` | latest deliveries |
| `POST …/webhooks/<id>/test` | send a test event |

For small reactions that don't need their own service, an [after hook](/docs/functions#reacting-after-a-write) may be simpler.
