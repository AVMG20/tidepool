# OAuth sign-in

Let your app's users sign in with Discord, Google, GitHub, or any OAuth 2.0 / OpenID Connect provider. You register an OAuth app with the provider and add its client ID and secret to your project. Every project has its own providers, and you can copy one to another project in two clicks.

## How it works

1. Your app calls `tp.auth.signInWithOAuth({ provider: 'github' })`, which sends the user to `/auth/v1/<ref>/authorize`.
2. Tidepool sends them on to the provider, which asks them to approve.
3. The provider sends them back to Tidepool's shared callback URL, which signs them in to the project.
4. Tidepool redirects to your `redirect_to` with a one-time `?code=`, and your app exchanges that code (with its PKCE verifier) for a normal [session](/docs/auth).

The user ends up with the same session (access token and refresh token) as an email and password sign-in, so the rest of your app doesn't change.

## Adding a provider

On the project's **Authentication** page, choose **Add provider** in the **Social sign-in** card. The dialog shows the **callback URL** to register with the provider; it is the same for every project:

```text
https://your-tidepool.example.com/auth/v1/oauth/callback
```

| Provider | Where to create the OAuth app | Default scopes |
| --- | --- | --- |
| GitHub | Settings → Developer settings → OAuth Apps | `read:user`, `user:email` |
| Google | Google Cloud console → APIs & Services → Credentials (OAuth client ID, web application) | `openid`, `email`, `profile` |
| Discord | Developer Portal → your application → OAuth2 | `identify`, `email` |
| Custom | any OAuth 2.0 / OpenID Connect provider | `openid`, `email`, `profile` |

Paste the provider's client ID and secret. The secret is encrypted and never shown again; leave it empty when editing to keep it. Each provider has a **slug**, the name apps sign in with (`github`, `google` and `discord` by default; a custom provider picks its own, such as `okta`, and keeps it). Slugs are lowercase letters, digits and dashes.

**Trust verified emails** decides whether a sign-in with this provider may join an existing OAuth-only user with the same verified email (see [Users and linked accounts](#users-and-linked-accounts)). It's on for GitHub, Google and Discord, which verify emails themselves, and off for custom providers. It never joins accounts that have a password.

A custom provider needs either an **issuer** (Tidepool reads its endpoints from `<issuer>/.well-known/openid-configuration`) or the three URLs: authorize, token and userinfo. You may override the scopes of any provider.

The switch next to a provider turns it off without losing its settings.

### Copying to another project

To use the same OAuth app in more than one project, choose **Copy from project** in the card, or **Copy to project** in a provider's menu. The copy includes the client secret, without ever showing it, and starts switched on. From then on the two are separate: changing or deleting one doesn't affect the other. Redirect URLs aren't copied.

## Redirect URLs

Add your app's URL to the **redirect URLs** in the same card: sign-ins only redirect back to URLs on that list, so nobody can use your project to send users elsewhere.

- A `redirect_to` matches an entry with the same scheme and host and a path at or below the entry's path: `https://app.example.com/auth` allows `https://app.example.com/auth/callback`.
- **Allow localhost** accepts any `http://localhost` or `127.0.0.1` URL, for development.
- Without a `redirect_to`, the first URL on the list is used.

## Managing providers over the API

With a key that has the `auth:admin` scope:

```bash
curl -X POST https://your-tidepool.example.com/api/v1/projects/<ref>/auth/providers \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{"provider": "github", "client_id": "Iv1.abc123", "client_secret": "..."}'

curl -X PUT https://your-tidepool.example.com/api/v1/projects/<ref>/auth/redirect-urls \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{"redirect_urls": ["https://app.example.com"], "allow_localhost": true}'
```

| Request | |
| --- | --- |
| `GET …/auth/providers` | the providers (never their secrets) and the callback URL |
| `POST …/auth/providers` | add one: `provider`, `client_id`, `client_secret`, and optionally `slug`, `name`, `scopes`, `trust_email`, `enabled`; for `custom` also `issuer`, or `authorize_url`, `token_url` and `userinfo_url` |
| `PATCH …/auth/providers/<slug>` | change the fields you send, such as `{"enabled": false}` |
| `DELETE …/auth/providers/<slug>` | remove one |
| `GET`, `PUT …/auth/redirect-urls` | read or replace the redirect URLs |

Agents use the MCP tools `list_oauth_providers`, `create_oauth_provider`, `update_oauth_provider`, `delete_oauth_provider` and `set_auth_redirect_urls`.

## Signing in with the JS client

```ts
// On the sign-in page: sends the browser to the provider.
await tp.auth.signInWithOAuth({
  provider: 'github',
  options: { redirectTo: 'https://app.example.com/auth/callback' },
})
```

```ts
// On https://app.example.com/auth/callback
const params = new URLSearchParams(location.search)
const code = params.get('code')
if (code) {
  const { data, error } = await tp.auth.exchangeCodeForSession(code)
  // data.session and data.user, as after signInWithPassword()
} else {
  console.error(params.get('error'), params.get('error_description'))
}
```

- `provider` is the provider's slug: `github`, `google`, `discord` or a custom one.
- `signInWithOAuth` keeps the PKCE verifier in the client's storage until the user comes back, so call `exchangeCodeForSession` in the same browser.
- `options.scopes` asks for extra scopes (space-separated); `options.skipBrowserRedirect: true` returns `{ url }` without navigating, for example to open it in a popup or a mobile browser.
- Without `redirectTo`, the project's first redirect URL is used.

See [Users & sessions](/docs/auth) for what you can do with the session afterwards.

## Signing in over HTTP

Without the JS client, the flow uses PKCE, so it is safe in browsers and mobile apps with no secret. Make a random `code_verifier` (43-128 characters) and its `code_challenge`, the base64url SHA-256 of the verifier, and keep the verifier (in `sessionStorage`, for example).

Send the user to:

```text
https://your-tidepool.example.com/auth/v1/<ref>/authorize
  ?provider=github
  &redirect_to=https://app.example.com/auth/callback
  &code_challenge=<challenge>
  &code_challenge_method=S256
  &apikey=<anon key>
```

`scopes` (space-separated) asks the provider for extra scopes on top of the configured ones. The user has 10 minutes to finish at the provider.

Tidepool redirects back to `redirect_to` with `?code=<auth code>`. Exchange it within 5 minutes; each code works once:

```bash
curl -X POST "https://your-tidepool.example.com/auth/v1/<ref>/token?grant_type=pkce" \
  -H "apikey: <anon key>" \
  -H "Content-Type: application/json" \
  -d '{"auth_code": "<code>", "code_verifier": "<verifier>"}'
```

The response is a session, the same as a password sign-in: `access_token`, `refresh_token`, `expires_in` and `user`.

## Errors

When a sign-in fails, Tidepool still redirects to `redirect_to`, with `?error=` and `error_description=` instead of a code, so your app can show what happened:

| `error` | Meaning |
| --- | --- |
| `access_denied` (or another code from the provider) | the user cancelled, or the provider refused |
| `email_not_verified` | the provider has no verified email address for the user |
| `account_exists` | a user with this email already exists and has a password (or the provider isn't set to trust emails): they sign in the way they did before, then connect this provider with `linkIdentity` |
| `identity_already_linked` | `linkIdentity` was used with a provider account that belongs to another user |
| `provider_disabled` | the provider was switched off or removed during sign-in |
| `invalid_request` | the sign-in took too long, the provider sent no code, or the user to link no longer exists |
| `server_error` | the provider couldn't be reached or answered unexpectedly |

Problems with the request itself, such as a `redirect_to` that isn't allowed or a provider that isn't enabled, are answered by `/authorize` directly with an error, without redirecting.

## Users and linked accounts

- The first sign-in with a provider creates a user, with no password, from the provider's verified email address, and their row in the [`users` table](/docs/auth#users-and-profiles). Empty `name`, `avatar_url` and `username` columns are filled from the provider profile on every sign-in (`data` keeps the raw `name`, `user_name` and `avatar_url` too).
- A user who signs in again with the same provider account is the same user, even if their email changed there.
- A new provider account whose verified email matches an existing user **never** joins a user who has a password: the sign-in redirects with `account_exists`, and the password and sessions are untouched. Tidepool doesn't verify emails on password sign-up yet, so the password may have been chosen by someone else who registered the address first; joining would hand them the account. The user signs in with their password and connects the provider from your app with `linkIdentity`.
- A matching user who only signs in with OAuth is joined when the provider is set to trust verified emails, and gets `email_confirmed_at`. Otherwise it's `account_exists` too.
- Providers that don't vouch for the email address can't sign in (`email_not_verified`).
- A user's GitHub, Google or Discord identity stays the same when you replace the OAuth app; a custom provider's identities are tied to its slug.
- Turning a provider off or deleting it stops new sign-ins; users who signed in with it keep their accounts.

## Connecting providers to a signed-in user

A signed-in user connects another provider with `linkIdentity`. The flow is the same as a sign-in: the user approves at the provider, comes back to `redirectTo` with a code, and `exchangeCodeForSession` returns a session for the same user.

```ts
await tp.auth.linkIdentity({ provider: 'google', redirectTo: 'https://app.example.com/auth/callback' })

const { data: { user } } = await tp.auth.getUser()
user.identities // [{ provider: 'google', email: '…', created_at: '…', last_sign_in_at: '…' }]

await tp.auth.unlinkIdentity('google')
```

Over HTTP, `POST /auth/v1/<ref>/user/identities` with the user's access token and `{"provider", "redirect_to", "code_challenge", "code_challenge_method": "S256"}` answers `{"url"}` to send the user to; `DELETE /auth/v1/<ref>/user/identities/<provider>` disconnects one and returns the user. A user has at most one account per provider. Disconnecting the user's last way to sign in (no password and no other provider) is refused with `400`; they can set a password first with `updateUser({ password })`, which needs no current password when they have none.
