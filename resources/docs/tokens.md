# Tokens & scopes

Every request carries a credential, and the credential's scopes decide what it may do. Scopes are coarse on purpose; finer rules belong in [Go hooks](/docs/functions).

## Sending a token

Send the token as a Bearer token. The `apikey` header and `?apikey=` query parameter work too, which is how browsers authenticate WebSockets.

```bash
curl https://your-tidepool.example.com/rest/v1/<ref>/todos \
  -H "Authorization: Bearer tp_anon_..."
```

## Kinds of credentials

| Credential | Prefix | Acts on | Use it in |
| --- | --- | --- | --- |
| Anon key | `tp_anon_` | one project | browsers and apps; safe to publish |
| Service key | `tp_sk_` | one project | servers, CI, agents |
| Account token | `tp_pat_` | all your projects | agents that create or manage projects |
| User token | `eyJ…` | one project | a signed-in user of your app |
| Dashboard token | `eyJ…` | one project | the dashboard itself (12 hours) |

A new project gets one anon key and one service key. The service key is shown once.

## Project scopes

| Scope | Grants |
| --- | --- |
| `data:read` | read rows, vector search, downloads, list buckets |
| `data:write` | write rows, upload and delete files, manage buckets |
| `schema:write` | create, alter and drop tables, columns and indexes |
| `sql` | run raw SQL, manage saved queries, download, back up and restore the database |
| `functions:write` | manage, test and read functions; manage secrets |
| `webhooks:write` | manage webhooks and read deliveries |
| `realtime` | open the realtime WebSocket |
| `auth:admin` | list, create and delete end users |

## Default scopes

| Credential | Scopes |
| --- | --- |
| Anon key | `data:read`, `realtime` |
| Service key | every project scope, unless you pick fewer |
| User token | `data:read`, `data:write`, `realtime` |
| Account token | every project scope on your projects, plus the account scopes you pick |

The anon key can't write: browsers write as signed-in users, and hooks decide what each user may change.

An anon key is public, so it can hold at most `data:read`, `data:write` and `realtime`. Asking for any other scope (`sql`, `schema:write`, `auth:admin`, ...) answers `422` with code `invalid_scope`; give those to a service key that stays on a server.

## Account tokens

Create account tokens under **Account tokens** in the user menu. Their own scopes are `projects:read`, `projects:create` and `projects:delete`.

```bash
curl https://your-tidepool.example.com/api/v1/projects \
  -H "Authorization: Bearer tp_pat_..."
```

## Creating a project token

Create tokens on the **API keys** page or through the API. The secret is returned once; Tidepool keeps only its hash.

```bash
curl -X POST https://your-tidepool.example.com/api/v1/projects/<ref>/tokens \
  -H "Authorization: Bearer tp_pat_..." \
  -H "Content-Type: application/json" \
  -d '{"name": "reporting agent", "role": "service", "scopes": ["data:read", "sql"], "expires_at": "2027-06-30T00:00:00Z"}'
```

```json
{
  "token": { "id": 7, "name": "reporting agent", "role": "service", "prefix": "tp_sk_Ab3d", "scopes": ["data:read", "sql"] },
  "secret": "tp_sk_Ab3dE..."
}
```

`role` is `service` (default) or `anon` (scopes limited to `data:read`, `data:write` and `realtime`). `expires_at` is optional. Only you in the dashboard, an account token or the dashboard token can manage tokens; a service key can't mint new keys.

## Revoking a token

Revocation takes effect on the next request.

```bash
curl -X DELETE https://your-tidepool.example.com/api/v1/projects/<ref>/tokens/7 \
  -H "Authorization: Bearer tp_pat_..."
```

## Roles inside functions

Hooks and functions see the caller as `ctx.User.Role`.

| Role | Who |
| --- | --- |
| `anon` | an anon key, or no key on a public function |
| `authenticated` | a user token; `ctx.User.ID` and `ctx.User.Email` are set |
| `service` | a service key, an account token or the dashboard |

## Good practice

- Ship only the anon key to clients.
- Give each agent its own named token with the fewest scopes that work.
- Set `expires_at` for short-lived jobs, and revoke a token the moment it leaks.
