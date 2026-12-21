# Environment & encryption

Keep your API keys out of function source: store them as project environment variables and read them with `ctx.Env`. For secrets your app stores per row, such as a user's third-party token, encrypt them with `ctx.Encrypt`. The `tidepool` package also has helpers for hashing, signatures, passwords and random tokens.

## Environment variables

Environment variables (also called secrets) hold API keys and settings for third-party services: an AI provider, email, payments. Add them under **Settings → Environment variables**, on the **Functions** page, with the `set_secret` MCP tool, or through the API with a key that has `functions:write`:

```bash
curl -X PUT https://your-tidepool.example.com/api/v1/projects/<ref>/secrets/OPENAI_API_KEY \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{"value": "sk-..."}'
```

Read them in any function, hook or job:

```go
key := ctx.Env("OPENAI_API_KEY") // "" when unset

res, err := ctx.Fetch("POST", "https://api.openai.com/v1/embeddings",
	map[string]any{"model": "text-embedding-3-small", "input": text},
	map[string]string{"Authorization": "Bearer " + key})
```

- Names use letters, digits and underscores and start with a letter or underscore, up to 128 characters, such as `STRIPE_KEY`.
- Values are write-only: the dashboard, the API (`GET …/secrets`) and MCP (`list_secrets`) only show names. To change a value, set it again; `DELETE …/secrets/<name>` (or `delete_secret`) removes it.
- A change applies to the next call of every function; nothing needs redeploying.
- Variables belong to one project and are only readable by its functions, never by clients.

## Encrypting stored values

`ctx.Encrypt` seals text so you can keep it in an ordinary text column, and `ctx.Decrypt` opens it again:

```go
// Store a user's GitHub token, encrypted.
sealed, err := ctx.Encrypt(token)
if err != nil {
	return err
}
_, err = ctx.DB.Insert("integrations", map[string]any{"user_id": ctx.User.ID, "token": sealed})
```

```go
// Later, in a job: read it back.
row, err := ctx.DB.First("SELECT token FROM integrations WHERE user_id = ?", userID)
if err != nil || row == nil {
	return err
}
token, err := ctx.Decrypt(row["token"].(string))
```

- Values look like `v1.…` and are AES-256-GCM encrypted under a key of this project's own, derived from the server's `APP_KEY` and the project ref. Each call gives a different value, even for the same text.
- `ctx.Decrypt` fails with a clear error when the value was tampered with, cut short, or encrypted by another project, so a value copied between projects can't be opened.
- Use environment variables for your own keys and `ctx.Encrypt` for secrets that belong to rows.

> Encryption needs `APP_KEY` on the server; without it both calls return `encryption is not available: the server has no APP_KEY`. Changing `APP_KEY` makes every previously encrypted value unreadable, so keep it safe when [self-hosting](/docs/self-hosting).

## Hashing and signatures

```go
tidepool.Hash(data)          // hex SHA-256
tidepool.HMAC(secret, data)  // hex HMAC-SHA256
tidepool.Equal(a, b)         // constant-time comparison
```

To check a signed callback from another service, compute the signature and compare it with `tidepool.Equal`, never with `==`:

```go
func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {
	want := tidepool.HMAC(ctx.Env("PAYMENTS_SIGNING_SECRET"), req.Text())
	if !tidepool.Equal(want, req.Header("X-Signature")) {
		return nil, tidepool.Reject(401, "bad signature")
	}
	// ... handle the event
	return map[string]any{"ok": true}, nil
}
```

## Passwords

```go
hash, err := tidepool.HashPassword(password) // bcrypt
ok := tidepool.CheckPassword(hash, password)
```

For passwords your app manages itself, such as a PIN on a shared resource; end users' own sign-in passwords are handled by [Auth](/docs/auth). Hashing takes about 50-100ms by design, well within a hook's 2 seconds.

## Random tokens and ids

```go
tidepool.RandomToken(32) // 32 random bytes as base64url (43 characters)
tidepool.UUID()          // a random UUID v4
```

`RandomToken` takes 1 to 1024 bytes; anything else gives 32. Use it for invite codes, API keys you hand out and unguessable links. Both use a cryptographically secure random source.
