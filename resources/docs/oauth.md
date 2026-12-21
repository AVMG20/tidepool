# OAuth sign-in

Let your app's users sign in with Discord, Google, GitHub, or any OAuth 2.0 / OpenID Connect provider. You register an OAuth app with the provider once, as an **OAuth connection** on your Tidepool account, and then turn it on for any of your projects. Every project shares one callback URL, so you never have to touch the provider's settings again when you add a project.

## How it works

1. Your app calls `tp.auth.signInWithOAuth({ provider: 'github' })`, which sends the user to `/auth/v1/<ref>/authorize`.
2. Tidepool sends them on to the provider, which asks them to approve.
3. The provider sends them back to Tidepool's shared callback URL, which signs them in to the project.
4. Tidepool redirects to your `redirect_to` with a one-time `?code=`, and your app exchanges that code (with its PKCE verifier) for a normal [session](/docs/auth).

The user ends up with the same session (access token and refresh token) as an email and password sign-in, so the rest of your app doesn't change.

## Creating a connection

Open **Account → OAuth connections** and add one. The page shows the **callback URL** to register with the provider:

```text
https://your-tidepool.example.com/auth/v1/oauth/callback
```

| Provider | Where to create the OAuth app | Default scopes |
| --- | --- | --- |
| GitHub | Settings → Developer settings → OAuth Apps | `read:user`, `user:email` |
| Google | Google Cloud console → APIs & Services → Credentials (OAuth client ID, web application) | `openid`, `email`, `profile` |
| Discord | Developer Portal → your application → OAuth2 | `identify`, `email` |
| Custom | any OAuth 2.0 / OpenID Connect provider | `openid`, `email`, `profile` |

Paste the provider's client ID and secret. The secret is encrypted and never shown again; leave it empty when editing a connection to keep it. Each connection has a **slug**, the name apps sign in with (`github`, `google` and `discord` by default; a custom connection picks its own, such as `okta`). Slugs are lowercase letters, digits and dashes.

A custom connection needs either an **issuer** (Tidepool reads its endpoints from `<issuer>/.well-known/openid-configuration`) or the three URLs: authorize, token and userinfo. You may override the scopes of any connection.

Connections belong to your account, not to a project. You can also manage them with an account token (`tp_pat_…`):

```bash
curl -X POST https://your-tidepool.example.com/api/v1/oauth/connections \
  -H "Authorization: Bearer tp_pat_..." \
  -H "Content-Type: application/json" \
  -d '{"provider": "github", "client_id": "Iv1.abc123", "client_secret": "..."}'
```

`GET /api/v1/oauth/connections` lists them with the callback URL and the projects that use each, and `PATCH`/`DELETE …/oauth/connections/<id>` change or remove one.

## Enabling it on a project

On the project's **Auth** page, the **Social sign-in** card lists your connections; switch on the ones this project offers. Then add your app's URL to the **redirect URLs**: sign-ins only redirect back to URLs on that list, so nobody can use your project to send users elsewhere.

- A `redirect_to` matches an entry with the same scheme and host and a path at or below the entry's path: `https://app.example.com/auth` allows `https://app.example.com/auth/callback`.
- **Allow localhost** accepts any `http://localhost` or `127.0.0.1` URL, for development.
- Without a `redirect_to`, the first URL on the list is used.

The same settings through the API, with a key that has the `auth:admin` scope:

```bash
curl -X PUT https://your-tidepool.example.com/api/v1/projects/<ref>/auth/providers/github \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{"enabled": true}'

curl -X PUT https://your-tidepool.example.com/api/v1/projects/<ref>/auth/redirect-urls \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{"redirect_urls": ["https://app.example.com"], "allow_localhost": true}'
```

`GET …/auth/providers` lists every connection with whether this project enables it, and `GET …/auth/redirect-urls` returns the list. Agents use the MCP tools `list_oauth_connections`, `list_oauth_providers`, `enable_oauth_provider`, `disable_oauth_provider` and `set_auth_redirect_urls`.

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

- `provider` is the connection's slug: `github`, `google`, `discord` or a custom one.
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

`scopes` (space-separated) asks the provider for extra scopes on top of the connection's. The user has 10 minutes to finish at the provider.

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
| `provider_disabled` | the connection was switched off for the project during sign-in |
| `invalid_request` | the sign-in took too long, or the provider sent no code |
| `server_error` | the provider couldn't be reached or answered unexpectedly |

Problems with the request itself, such as a `redirect_to` that isn't allowed or a provider that isn't enabled, are answered by `/authorize` directly with an error, without redirecting.

## Users and linked accounts

- The first sign-in with a provider creates a user, with no password, from the provider's verified email address. `data` gets the provider's `name`, `user_name` and `avatar_url` where it has them.
- A user who signs in again with the same provider account is the same user, even if their email changed there.
- A new provider account whose verified email matches an existing user is linked to that user. Because Tidepool never verified the email of a password sign-up, linking removes that user's password and ends their sessions, so whoever chose the password can't keep using the account.
- Providers that don't vouch for the email address can't sign in (`email_not_verified`).
- GitHub, Google and Discord identities are shared across connections of the same provider; a custom connection's are its own.
- Turning a provider off stops new sign-ins; users who signed in with it keep their accounts.
