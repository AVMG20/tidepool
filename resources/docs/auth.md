# Auth

Each project has its own end users, who sign in with email and password and get a JWT. They are stored in the project database (in the hidden `_tp_users` table), separate from Tidepool accounts.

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
  "user": { "id": "8b0d6c1e-…", "email": "ada@example.com", "data": { "name": "Ada" }, "created_at": "…", "last_sign_in_at": "…" }
}
```

## Getting the current user

Send the access token to `/user`. A missing or expired token returns `401`.

```ts
const { data: { user } } = await tp.auth.getUser()
```

```bash
curl https://your-tidepool.example.com/auth/v1/<ref>/user \
  -H "Authorization: Bearer <access_token>"
```

## Signing out

Tokens are stateless, so signing out forgets the session on the client.

```ts
await tp.auth.signOut()
```

## Reacting to sign in and out

```ts
tp.auth.onAuthStateChange((event, session) => {
  if (event === 'SIGNED_OUT') showLogin()
})
```

Tokens last one hour and there are no refresh tokens. When a session expires the client emits `TOKEN_EXPIRED` and `SIGNED_OUT`.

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
```

A deleted user's token keeps working until it expires, unless your hooks check that the user still exists.
