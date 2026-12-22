# Auth

Each project has its own end users, who sign in with email and password or [with GitHub, Google, Discord or any OAuth provider](/docs/oauth). Signing in starts a session: a JWT that is valid for an hour, plus a refresh token that gets the next one. Users stay signed in as long as they come back at least once every 30 days. Credentials and sessions are stored in the project database, in [system tables](#system-tables) you can look into, separate from Tidepool accounts. Everything else about a user lives in a normal table you can see and change: [`users`](#users-and-profiles).

## Signing up

`signUp()` creates the user and signs them in. The password must be 6 to 72 characters. The optional `data` fills columns of the user's row in the [`users` table](#users-and-profiles).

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

The response is `201` with a session. An email that is already registered returns `409`. A `data` key that isn't a column of `users` returns `400` (`bad_request`), and so does one end users may not set, such as a read-only `role` column (`read_only_column`); nothing is created. Column rules answer `422` with per-field messages, and `users` hooks can reject the sign-up.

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
  "user": {
    "id": "8b0d6c1e-…",
    "email": "ada@example.com",
    "name": "Ada",
    "avatar_url": null,
    "created_at": "…",
    "last_sign_in_at": "…",
    "email_confirmed_at": null,
    "has_password": true,
    "identities": [],
    "data": {}
  }
}
```

Sign-in, sign-up, refresh, sign-out and password changes share a limit of 30 requests a minute per client.

## Signing in with OAuth

Users can also sign in with GitHub, Google, Discord, or any OAuth 2.0 / OpenID Connect provider. Add the provider in the **Social sign-in** card on the project's **Authentication** page and list your app's redirect URLs.

```ts
await tp.auth.signInWithOAuth({ provider: 'github', options: { redirectTo: 'https://app.example.com/auth/callback' } })

// on /auth/callback
const code = new URLSearchParams(location.search).get('code')
if (code) await tp.auth.exchangeCodeForSession(code)
```

The result is a normal session. Empty `name` and `avatar_url` columns are filled from the provider profile. An OAuth sign-in never joins an account that has a password; see [Linking providers](#linking-providers) for how accounts with the same email are handled, and [OAuth sign-in](/docs/oauth) for provider setup, the redirect allowlist, the HTTP flow and error codes.

## Getting the current user

Send the access token to `/user`. A missing or expired token returns `401`.

```ts
const { data: { user } } = await tp.auth.getUser()
```

```bash
curl https://your-tidepool.example.com/auth/v1/<ref>/user \
  -H "Authorization: Bearer <access_token>"
```

The user carries their `users` row (see below), `has_password`, `email_confirmed_at` and `identities`, the providers they can sign in with.

## Users and profiles

Every project has a `users` table with one row per end user. It's a normal table: open it in the Table Editor and add the columns your app needs, with defaults, [rules](/docs/rest#validation-rules), hidden and read-only flags, and foreign keys from other tables to `users.id`. New projects start with `name` and `avatar_url`; **Add common fields** in the Table Editor adds `first_name`, `last_name`, `username` (unique), `phone`, `bio`, `locale` and `role` (read-only for users, default `member`) in one go.

| Column | |
| --- | --- |
| `id` | The user's id, and the table's [owner](/docs/rest#read-scope-only-your-own-rows) column. |
| `email` | Their sign-in email. |
| `created_at` | When they signed up. |
| `last_sign_in_at` | When they last signed in. |
| `email_confirmed_at` | When a trusted OAuth provider confirmed the email. |

These system columns (with a lock in the Table Editor) are kept in sync by Tidepool Auth. Nobody can set them, not even the service role, and they can't be dropped, renamed or retyped; you can only hide them from clients. The `users` table itself can't be dropped or renamed, and can't have columns named `password`, `password_hash`, `data`, `identities` or `has_password`. Credentials never appear in it.

What the columns do:

- **Sign-up** creates the row in the same transaction as the user, with the `data` you pass, and runs the table's hooks. Hooks see the writer as `ctx.User.Role == "auth"`, `ctx.User.ID` as the new user's id and `w.Source` as `signup`, `admin` or `oauth`, so a `before_insert` hook can fill defaults or reject a sign-up.
- **`getUser()`** and `session.user` include the row's columns (except hidden ones).
- **`updateUser({ data })`** updates the row with the same checks as a REST update: unknown and read-only columns return `400`, rules and hooks apply.
- **REST and realtime** treat `users` like any table with an owner column: a signed-in user reads and updates only their own row, and the anon key sees none. The service role reads every row and may set read-only columns (such as `role`).
- **Rows come and go with users.** Inserting or deleting `users` rows through REST or the MCP row tools is refused (`403`): create users with sign-up, the table editor's **Add user** or the management API, and [delete the user](#managing-users) to delete the row.

```ts
await tp.auth.updateUser({ data: { name: 'Ada Lovelace', username: 'ada' } })

const { data: { user } } = await tp.auth.getUser()
user.username // 'ada'
```

```bash
curl -X PUT https://your-tidepool.example.com/auth/v1/<ref>/user \
  -H "Authorization: Bearer <access_token>" \
  -H "Content-Type: application/json" \
  -d '{"data": {"name": "Ada Lovelace"}}'
```

In a [function](/docs/functions), read the caller's profile from the table: `profile, err := ctx.DB.First("SELECT * FROM users WHERE id = ?", ctx.User.ID)`.

A few things to know:

- **Existing projects** get the table the first time they're used after the update. Existing users get a row, with values copied from their old `data` where a key matches a column. `data` stays on the user object for compatibility; new sign-ups no longer write to it.
- **A table you already called `users`** is left alone: it keeps its columns and rules, and Tidepool doesn't manage its rows. Sign-up `data` is then stored in `data`, as before. To switch to managed profiles, rename your table; Tidepool creates a new `users` the next time the project opens.
- **Raw SQL** (the SQL editor, `execute_sql`, `ctx.DB.Exec`) skips these checks, as it skips rules and hooks everywhere. Don't edit the system columns with it.

## Linking providers

A user can sign in with a password, with one or more OAuth providers, or with both. A signed-in user connects another provider with `linkIdentity()` and disconnects one with `unlinkIdentity()`:

```ts
await tp.auth.linkIdentity({ provider: 'google', redirectTo: 'https://app.example.com/auth/callback' })
// back on /auth/callback: exchangeCodeForSession(code); it's the same user

await tp.auth.unlinkIdentity('google')
```

Disconnecting the last way to sign in (no password and no other provider) is refused with `400`. A provider account that already belongs to another user can't be connected (`identity_already_linked`).

When someone signs in with a provider that isn't connected to any user yet, but whose verified email matches an existing user:

- **The account has a password:** the sign-in is refused with `account_exists` ("An account with this email already exists. Sign in with your password, then connect Google from your account."). The password and sessions are untouched. The user signs in with their password and calls `linkIdentity()`.
- **The account only uses OAuth:** the provider is connected and the user is signed in, but only when the provider is set to **trust verified emails** (on by default for GitHub, Google and Discord, off for custom ones; change it by editing the provider). Otherwise it's `account_exists` too.

Why: Tidepool doesn't verify emails on password sign-up yet, so anyone can register a password account with someone else's address. If an OAuth sign-in joined that account, the person who registered it first would keep a working password on the real owner's account. Refusing the join closes that hole. Provider-verified emails are a safe match between OAuth-only accounts, because every way into them was vouched for by a provider. Once Tidepool can confirm emails on sign-up, joining confirmed password accounts may become a project option.

A pre-registered address still blocks its real owner: if someone signed up with your email and a password, you can't sign in with Google using that email until the account is deleted. Delete such accounts on the Authentication page.

`email_confirmed_at` is set when a provider with trusted emails signs a user in with their account's email. Users who signed up with OAuth have no password (`has_password: false`); they can set one without `currentPassword`.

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

The user sends their current password with the new one. This ends all of their sessions; the device that made the change gets a new one. A user who signed up with OAuth and has no password yet sets one without `currentPassword`.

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

Attach it to `before_update` and `before_delete`. `ctx.User.Role` is `anon`, `authenticated` or `service`, and `auth` in `users` hooks when Tidepool Auth writes a profile row (sign-up, provider profile fill, deletion).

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

Open the `users` table in the table editor to see, add and delete users, sign them out everywhere, and follow a user to their sessions and connected accounts. The management API does the same with the `auth:admin` scope.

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

Creating a user takes the same `data` as sign-up; the service role may also set read-only columns. Deleting a user deletes their `users` row and connected providers and ends their sessions, and so does **Sign out everywhere** in the table editor (or the `sign_out_user` MCP tool). Access tokens already issued keep working until they expire, at most an hour later, unless your hooks check that the user still exists.

## System tables

What Tidepool keeps about your project's auth is in the project database too. The **System** tab of the table editor shows it:

| Table | One row per |
| --- | --- |
| `_tp_users` | account: email, sign-in times, whether it has a password |
| `_tp_sessions` | signed-in device: user, user agent, last use, expiry |
| `_tp_identities` | connected OAuth account |
| `_tp_auth_codes` | OAuth sign-in in progress |
| `_tp_column_meta` | column with settings such as hidden, read-only, owner or rules |

They are read-only, and password and token hashes show as `••••••••`. Keys with the `auth:admin` scope read them like any table; anon keys and signed-in users never can.

```bash
curl "https://your-tidepool.example.com/rest/v1/<ref>/_tp_sessions?user_id=eq.<user-id>&order=last_used_at.desc" \
  -H "Authorization: Bearer tp_sk_..."
```

`GET /api/v1/projects/<ref>/tables?system=true` lists them with their columns. Over MCP, use `list_tables` with `system: true`, then `select_rows`.
