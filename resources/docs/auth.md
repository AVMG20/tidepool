# Auth

Each project has its own end users, who sign in with email and password or [with GitHub, Google, Discord or any OAuth provider](/docs/oauth). Signing in starts a session: a JWT that is valid for an hour, plus a refresh token that gets the next one. Users stay signed in as long as they come back at least once every 30 days. Users and sessions are stored in the project database (in the hidden `_tp_users` and `_tp_sessions` tables), separate from Tidepool accounts.

## Signing up

`signUp()` creates the user and signs them in. The password must be 6 to 72 characters, and `data` is optional metadata.

```ts
const { data, error } = await tp.auth.signUp({
  email: 'ada@example.com',
  password: 'correct horse',
  options: { data: { name: 'Ada' } },
})
```

```bash
curl -X POST https://your-tidepool.example.com/auth/v1/<ref>/signup \
  -H "Authorization: Bearer tp_anon_..." \
  -H "Content-Type: application/json" \
  -d '{"email": "ada@example.com", "password": "correct horse", "data": {"name": "Ada"}}'
```

The response is `201` with a session. An email that is already registered returns `409`.

## Signing in

`signInWithPassword()` returns a session and stores it. Wrong credentials return `400` with `invalid_credentials`.

```ts
const { data, error } = await tp.auth.signInWithPassword({ email: 'ada@example.com', password: 'correct horse' })
```

```bash
curl -X POST https://your-tidepool.example.com/auth/v1/<ref>/token \
  -H "Authorization: Bearer tp_anon_..." \
  -H "Content-Type: application/json" \
  -d '{"email": "ada@example.com", "password": "correct horse"}'
```

```json
{
  "access_token": "eyJhbGciOiJIUzI1NiIs...",
  "token_type": "bearer",
  "expires_in": 3600,
  "expires_at": 1798732800,
  "refresh_token": "q2V0b3Bvb2wtc2Vzc2lvbi1pZC…",
  "user": { "id": "8b0d6c1e-…", "email": "ada@example.com", "data": { "name": "Ada" }, "created_at": "…", "last_sign_in_at": "…" }
}
```

Sign-in, sign-up, refresh, sign-out and password changes share a limit of 30 requests a minute per client.

## Signing in with OAuth

Users can also sign in with GitHub, Google, Discord, or any OAuth 2.0 / OpenID Connect provider. Add the OAuth app once under **Account → OAuth connections**, then switch it on in the project's **Social sign-in** card and list your app's redirect URLs.

```ts
await tp.auth.signInWithOAuth({ provider: 'github', options: { redirectTo: 'https://app.example.com/auth/callback' } })

// on /auth/callback
const code = new URLSearchParams(location.search).get('code')
if (code) await tp.auth.exchangeCodeForSession(code)
```

The result is a normal session. A provider account whose verified email matches an existing user is linked to that user, and that user's password is removed. See [OAuth sign-in](/docs/oauth) for provider setup, the redirect allowlist, the HTTP flow and error codes.

## Getting the current user

Send the access token to `/user`. A missing or expired token returns `401`.

```ts
const { data: { user } } = await tp.auth.getUser()
```

```bash
curl https://your-tidepool.example.com/auth/v1/<ref>/user \
  -H "Authorization: Bearer <access_token>"
```

## Staying signed in

The access token lasts an hour. Before it runs out, exchange the refresh token for a new pair. The JS client does this by itself: shortly before expiry, when a page loads with an expired token, and once after a 401.

```bash
curl -X POST 'https://your-tidepool.example.com/auth/v1/<ref>/token?grant_type=refresh_token' \
  -H "Authorization: Bearer tp_anon_..." \
  -H "Content-Type: application/json" \
  -d '{"refresh_token": "q2V0b3Bvb2wtc2Vzc2lvbi1pZC…"}'
```

The answer is a new session with a new refresh token; keep that one. Each refresh extends the session to 30 days from now, so a session only ends when it goes unused for 30 days, when the user signs out, or when it is revoked.

Refresh tokens are single use. If two tabs or a retried request use the same token within 30 seconds, both get the session's current tokens. A token reused later than that can only be a copy, so the session is revoked and every device on it has to sign in again. A refused refresh answers `400` with `invalid_grant` and a message that says why.

## Signing out

`signOut()` ends the session on the server and forgets it on the device. `scope: 'global'` signs the user out on every device, `'others'` everywhere but here.

```ts
await tp.auth.signOut()
await tp.auth.signOut({ scope: 'global' })
```

```bash
curl -X POST https://your-tidepool.example.com/auth/v1/<ref>/logout \
  -H "Authorization: Bearer <access_token>"

# with an expired access token, send the refresh token instead
curl -X POST https://your-tidepool.example.com/auth/v1/<ref>/logout \
  -H "Authorization: Bearer tp_anon_..." \
  -H "Content-Type: application/json" \
  -d '{"refresh_token": "…"}'
```

An access token stays valid until it expires (at most an hour) after its session ends. Realtime connections close when it does.

## Changing the password

The user sends their current password with the new one. This ends all of their sessions; the device that made the change gets a new one.

```ts
const { error } = await tp.auth.updateUser({ password: 'new password', currentPassword: 'correct horse' })
```

```bash
curl -X PUT https://your-tidepool.example.com/auth/v1/<ref>/user \
  -H "Authorization: Bearer <access_token>" \
  -H "Content-Type: application/json" \
  -d '{"password": "new password", "current_password": "correct horse"}'
```

## Reacting to sign in and out

```ts
tp.auth.onAuthStateChange((event, session) => {
  if (event === 'SIGNED_OUT') showLogin()
})
```

Events are `INITIAL_SESSION`, `SIGNED_IN`, `TOKEN_REFRESHED`, `USER_UPDATED`, `SIGNED_OUT` and `TOKEN_EXPIRED`. `TOKEN_EXPIRED` followed by `SIGNED_OUT` means the session ended on the server (expired, revoked, or signed out elsewhere). Being offline does not sign anyone out: the client keeps the session and tries again.

## What a user may do

A user's token carries `data:read`, `data:write` and `realtime`. For "users only see and change their own rows", mark the table's `user_id` column as its [owner](/docs/rest#read-scope-only-your-own-rows); no code needed. Anything finer, such as "only the author may edit a post", belongs in a [Go hook](/docs/functions), which sees the caller in `ctx.User`. To limit what users can read, use a [`before_select` hook](/docs/hooks#scoping-reads).

```go
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	if ctx.User.Role == "service" {
		return nil
	}
	if w.Old["author_id"] != ctx.User.ID {
		return tidepool.Reject(403, "only the author can change this post")
	}
	return nil
}
```

Attach it to `before_update` and `before_delete`. `ctx.User.Role` is `anon`, `authenticated` or `service`.

## Stamping the author

A `before_insert` hook can fill in the owner, so clients can't fake it.

```go
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	if ctx.User.Role != "authenticated" {
		return tidepool.Reject(401, "sign in first")
	}
	w.New["author_id"] = ctx.User.ID
	return nil
}
```

## Managing users

The dashboard's **Authentication** page lists, creates and deletes users. The management API does the same with the `auth:admin` scope.

```bash
curl https://your-tidepool.example.com/api/v1/projects/<ref>/users \
  -H "Authorization: Bearer tp_sk_..."

curl -X POST https://your-tidepool.example.com/api/v1/projects/<ref>/users \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{"email": "grace@example.com", "password": "hopper1906"}'

curl -X DELETE https://your-tidepool.example.com/api/v1/projects/<ref>/users/<user-id> \
  -H "Authorization: Bearer tp_sk_..."

# sign a user out on every device
curl -X DELETE https://your-tidepool.example.com/api/v1/projects/<ref>/users/<user-id>/sessions \
  -H "Authorization: Bearer tp_sk_..."
```

Deleting a user ends their sessions, and so does **Sign out everywhere** on the Authentication page (or the `sign_out_user` MCP tool). Access tokens already issued keep working until they expire, at most an hour later, unless your hooks check that the user still exists.
