import type { DocContext, Example } from './examples';

export interface GuideSection {
    id: string;
    title: string;
    /** Markdown: one or two sentences under the title. */
    intro: string;
    examples: Example[];
}

function auth(ctx: DocContext) {
    return `-H "Authorization: Bearer ${ctx.key}"`;
}

const ERRORS_TABLE = `| Status | Code | When |
| --- | --- | --- |
| 400 | \`bad_request\` | A malformed filter or body, an unknown column, an update or delete without a filter |
| 400 | \`invalid_credentials\` | Wrong email or password on sign-in |
| 401 | \`unauthorized\` | No key, or an expired or unknown one |
| 403 | \`forbidden\` | The key lacks the scope this call needs |
| 404 | \`not_found\` | Unknown table, row, bucket or file |
| 409 | \`conflict\` | A unique constraint, or an email that is already registered |
| 422 | \`validation_failed\` | A column's validation rules failed; \`fields\` lists the messages per column |
| 422 | \`rejected\` | A before hook called \`tidepool.Reject\` (the hook may pick another status) |
| 507 | \`quota_exceeded\` | The project owner's storage quota is full: inserts, updates and uploads are refused |`;

export function guideSections(ctx: DocContext, mcpUrl: string): Record<string, GuideSection> {
    const base = ctx.url;
    const ref = ctx.ref;
    const ws = `${base.replace(/^http/, 'ws')}/realtime/v1/${ref}`;
    const service = '-H "Authorization: Bearer $TIDEPOOL_SERVICE_KEY"';

    return {
        authentication: {
            id: 'authentication',
            title: 'Authentication',
            intro: 'Every request sends a key as `Authorization: Bearer <key>`; WebSockets use `?apikey=<key>`. What a key can do depends on its scopes. There is no row-level security: fine-grained rules live in Go hooks.',
            examples: [
                {
                    id: 'keys',
                    title: 'Choosing a key',
                    text: `- **Anon key** (\`tp_anon_…\`): safe in browsers. Reads rows and listens to realtime.
- **Signed-in user** (a JWT from \`/auth/v1/${ref}/token\`): reads and writes rows; your hooks see the user in \`ctx.User\`.
- **Service key** (\`tp_sk_…\`): a secret for servers and agents, with the scopes you chose on the API keys page.`,
                    js: '',
                    curl: '',
                },
                {
                    id: 'sending-a-key',
                    title: 'Sending a key',
                    text: 'The client sends the key with every request. Once a user signs in, it sends their JWT instead.',
                    js: `import { createClient } from '@tidepool/js'

const tp = createClient('${base}', '${ref}', ${ctx.jsKey})`,
                    curl: `curl '${base}/rest/v1/${ref}/todos' \\
  ${auth(ctx)}`,
                },
                {
                    id: 'errors',
                    title: 'Handling errors',
                    text: `Errors are always \`{"error": {"code", "message"}}\` with a matching HTTP status. The client never throws for them: every call resolves to \`{ data, error }\`.

${ERRORS_TABLE}`,
                    js: `const { data, error } = await tp.from('comments').insert({ post_id: 7, body: 'Nice!' })

if (error) {
  // { code: 'rejected', message: 'comments can only be added to public posts', status: 422 }
  console.error(error.status, error.code, error.message)
}`,
                    curl: `curl -i -X POST '${base}/rest/v1/${ref}/comments' \\
  ${auth(ctx)} \\
  -H "Content-Type: application/json" \\
  -d '{"post_id": 7, "body": "Nice!"}'

# HTTP/1.1 422 Unprocessable Entity
# {"error":{"code":"rejected","message":"comments can only be added to public posts"}}`,
                },
            ],
        },

        users: {
            id: 'users',
            title: 'Users',
            intro: "Your app's users sign up with an email and password and get a JWT. They live in your project database, hidden from the REST API; sign-up and sign-in work with the anon key.",
            examples: [
                {
                    id: 'signing-up',
                    title: 'Signing up',
                    text: 'Creates the user and signs them in. Profile fields go in `data`.',
                    js: `const { data, error } = await tp.auth.signUp({
  email: 'ada@example.com',
  password: 'correct horse battery staple',
  options: { data: { name: 'Ada' } },
})`,
                    curl: `curl -X POST '${base}/auth/v1/${ref}/signup' \\
  ${auth(ctx)} \\
  -H "Content-Type: application/json" \\
  -d '{"email": "ada@example.com", "password": "correct horse battery staple", "data": {"name": "Ada"}}'`,
                    scope: 'data:read',
                },
                {
                    id: 'signing-in',
                    title: 'Signing in',
                    text: 'Returns `{access_token, token_type, expires_in, user}`. The client keeps the session in localStorage and uses it for later requests.',
                    js: `const { data, error } = await tp.auth.signInWithPassword({
  email: 'ada@example.com',
  password: 'correct horse battery staple',
})`,
                    curl: `curl -X POST '${base}/auth/v1/${ref}/token' \\
  ${auth(ctx)} \\
  -H "Content-Type: application/json" \\
  -d '{"email": "ada@example.com", "password": "correct horse battery staple"}'`,
                    scope: 'data:read',
                },
                {
                    id: 'current-user',
                    title: 'Getting the current user',
                    text: 'Validates the access token and returns its user.',
                    js: `const { data, error } = await tp.auth.getUser()

console.log(data?.user.email)`,
                    curl: `curl '${base}/auth/v1/${ref}/user' \\
  -H "Authorization: Bearer $ACCESS_TOKEN"`,
                },
                {
                    id: 'auth-state',
                    title: 'Reacting to sign-in and sign-out',
                    text: 'The callback runs once right away and again on every change. Signing out only forgets the token, because JWTs are stateless.',
                    js: `tp.auth.onAuthStateChange((event, session) => {
  console.log(event, session?.user.email) // INITIAL_SESSION, SIGNED_IN, SIGNED_OUT…
})

await tp.auth.signOut()`,
                    curl: '',
                },
                {
                    id: 'managing-users',
                    title: 'Managing users',
                    text: 'List, create and delete users with the management API and a key with `auth:admin`.',
                    js: `await fetch('${base}/api/v1/projects/${ref}/users', {
  method: 'POST',
  headers: {
    Authorization: \`Bearer \${process.env.TIDEPOOL_SERVICE_KEY}\`,
    'Content-Type': 'application/json',
  },
  body: JSON.stringify({ email: 'grace@example.com', password: 'a long password' }),
})`,
                    curl: `curl -X POST '${base}/api/v1/projects/${ref}/users' \\
  ${service} \\
  -H "Content-Type: application/json" \\
  -d '{"email": "grace@example.com", "password": "a long password"}'`,
                    scope: 'auth:admin',
                },
            ],
        },

        storage: {
            id: 'storage',
            title: 'Storage',
            intro: 'Files live in buckets. Public buckets serve files and image renders without a key; uploads and deletes need a signed-in user or a key with `data:write`.',
            examples: [
                {
                    id: 'uploading',
                    title: 'Uploading files',
                    text: 'Send the raw body or a multipart `file` field. Uploading to an existing path replaces the file and its cached renders.',
                    js: `const { data, error } = await tp.storage
  .from('avatars')
  .upload('users/42.png', file)`,
                    curl: `curl -X PUT '${base}/storage/v1/${ref}/object/avatars/users/42.png' \\
  ${auth(ctx)} \\
  -H "Content-Type: image/png" \\
  --data-binary @avatar.png`,
                    scope: 'data:write',
                },
                {
                    id: 'downloading',
                    title: 'Downloading files',
                    text: '`download` resolves to a Blob. For public buckets, link to the file directly.',
                    js: `const { data: blob } = await tp.storage.from('avatars').download('users/42.png')

const { data } = tp.storage.from('avatars').getPublicUrl('users/42.png')
img.src = data.publicUrl`,
                    curl: `curl -o avatar.png '${base}/storage/v1/${ref}/object/avatars/users/42.png' \\
  ${auth(ctx)}`,
                },
                {
                    id: 'image-transforms',
                    title: 'Resizing images',
                    text: 'The render endpoint takes `width`, `height`, `format` (webp, jpeg, png), `quality` (1-100) and `fit` (cover, contain, fill). Renders are cached.',
                    js: `const { data } = tp.storage.from('avatars').getPublicUrl('users/42.png', {
  transform: { width: 256, height: 256, format: 'webp', quality: 80 },
})`,
                    curl: `curl -o thumb.webp '${base}/storage/v1/${ref}/render/avatars/users/42.png?width=256&height=256&format=webp&quality=80&fit=cover' \\
  ${auth(ctx)}`,
                },
                {
                    id: 'deleting-files',
                    title: 'Deleting files',
                    text: 'Removes the files and their cached renders.',
                    js: `await tp.storage.from('avatars').remove(['users/42.png'])`,
                    curl: `curl -X DELETE '${base}/storage/v1/${ref}/object/avatars/users/42.png' \\
  ${auth(ctx)}`,
                    scope: 'data:write',
                },
                {
                    id: 'listing-files',
                    title: 'Listing files',
                    text: 'Listing goes through the management API, so call it from a server with a project key.',
                    js: `const { data: files } = await tp.storage.from('avatars').list('users/')`,
                    curl: `curl '${base}/api/v1/projects/${ref}/buckets/avatars/objects?prefix=users/' \\
  ${service}`,
                    scope: 'data:read',
                },
            ],
        },

        functions: {
            id: 'functions',
            title: 'Functions',
            intro: `Go functions with HTTP enabled answer any method at \`/functions/v1/${ref}/{slug}\`. Public functions need no key; the others see the caller in \`ctx.User\`.`,
            examples: [
                {
                    id: 'invoking',
                    title: 'Invoking a function',
                    text: 'Objects are sent as JSON and JSON responses are parsed. A non-2xx response comes back as `error`.',
                    js: `const { data, error } = await tp.functions.invoke('hello', {
  body: { name: 'Ada' },
})`,
                    curl: `curl -X POST '${base}/functions/v1/${ref}/hello' \\
  ${auth(ctx)} \\
  -H "Content-Type: application/json" \\
  -d '{"name": "Ada"}'`,
                },
                {
                    id: 'writing',
                    title: 'Writing a function',
                    text: 'A function is a `package main` file with `Handle` for HTTP and/or `Hook` for row writes. Saving it deploys it; there is no build step.',
                    js: `package main

import "tidepool"

func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {
	var in struct{ Name string \`json:"name"\` }
	if err := req.JSON(&in); err != nil || in.Name == "" {
		return nil, tidepool.Reject(400, "send a name")
	}
	return map[string]any{"message": "Hello " + in.Name}, nil
}`,
                    jsLang: 'go',
                    jsTitle: 'hello.go',
                    curl: '',
                },
                {
                    id: 'hooks',
                    title: 'Validating writes with hooks',
                    text: 'Attach a function to a table event such as `before_insert`. Returning `Reject` stops the write, and the caller gets your status and message.',
                    js: `func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	post, err := ctx.DB.First("SELECT public FROM posts WHERE id = ?", w.New["post_id"])
	if err != nil || post == nil || post["public"] != int64(1) {
		return tidepool.Reject(422, "comments can only be added to public posts")
	}
	return nil
}`,
                    jsLang: 'go',
                    jsTitle: 'comments_guard.go',
                    curl: '',
                },
            ],
        },

        realtime: {
            id: 'realtime',
            title: 'Realtime',
            intro: `One WebSocket at \`${ws}\` carries row changes, broadcast messages and presence. The client reconnects with backoff and resubscribes for you.`,
            examples: [
                {
                    id: 'listening-to-changes',
                    title: 'Listening to changes',
                    text: 'Subscribe to a table or `*`, pick events, and optionally filter with `column=op.value` (`eq`, `neq`, `gt`, `gte`, `lt`, `lte`, `in`).',
                    js: `const channel = tp
  .channel('todos')
  .on('change', { table: 'todos', event: 'INSERT', filter: 'done=eq.false' }, (change) => {
    console.log(change.record)
  })
  .subscribe((status) => console.log(status))`,
                    curl: `websocat '${ws}?apikey=${ctx.key}'

{"type":"subscribe","id":"s1","table":"todos","events":["INSERT"],"filter":"done=eq.false"}`,
                    curlTitle: 'WebSocket',
                    scope: 'realtime',
                },
                {
                    id: 'broadcast',
                    title: 'Broadcasting messages',
                    text: 'Send short-lived messages to everyone else on a named channel. The sender does not get its own copy.',
                    js: `const room = tp
  .channel('room1')
  .on('broadcast', { event: 'cursor' }, ({ payload }) => moveCursor(payload))
  .subscribe()

room.send({ event: 'cursor', payload: { x: 120, y: 48 } })`,
                    curl: `{"type":"join","channel":"room1"}
{"type":"broadcast","channel":"room1","event":"cursor","payload":{"x":120,"y":48}}`,
                    curlLang: 'json',
                    curlTitle: 'WebSocket messages',
                    scope: 'realtime',
                },
                {
                    id: 'presence',
                    title: 'Tracking presence',
                    text: 'Share a small state object and receive the full member list whenever someone joins, updates or leaves.',
                    js: `const room = tp
  .channel('room1')
  .on('presence', (members) => renderAvatars(members))
  .subscribe()

room.track({ user: 'ada' })`,
                    curl: `{"type":"join","channel":"room1","presence":{"user":"ada"}}
{"type":"leave","channel":"room1"}`,
                    curlLang: 'json',
                    curlTitle: 'WebSocket messages',
                    scope: 'realtime',
                },
            ],
        },

        webhooks: {
            id: 'webhooks',
            title: 'Webhooks',
            intro: 'Webhooks POST committed changes on the tables you choose to your URL, signed with the webhook secret. Failed deliveries are retried up to three times.',
            examples: [
                {
                    id: 'creating',
                    title: 'Creating a webhook',
                    text: 'Leave out `table` to receive every table. The response includes the signing secret, shown only once.',
                    js: `const res = await fetch('${base}/api/v1/projects/${ref}/webhooks', {
  method: 'POST',
  headers: {
    Authorization: \`Bearer \${process.env.TIDEPOOL_SERVICE_KEY}\`,
    'Content-Type': 'application/json',
  },
  body: JSON.stringify({ url: 'https://example.com/hooks', table: 'orders', events: ['INSERT'] }),
})
const { secret } = await res.json()`,
                    curl: `curl -X POST '${base}/api/v1/projects/${ref}/webhooks' \\
  ${service} \\
  -H "Content-Type: application/json" \\
  -d '{"url": "https://example.com/hooks", "table": "orders", "events": ["INSERT"]}'`,
                    scope: 'webhooks:write',
                },
                {
                    id: 'payload',
                    title: 'The payload',
                    text: 'Each delivery also carries `X-Tidepool-Event` and `X-Tidepool-Delivery` headers. Changes made with raw SQL have no `record`.',
                    js: `{
  "type": "INSERT",
  "table": "orders",
  "record": { "id": 42, "total": 1999 },
  "old_record": null,
  "project": "${ref}",
  "commit_timestamp": "2026-12-21T10:15:03.120Z"
}`,
                    jsLang: 'json',
                    jsTitle: 'Request body',
                    curl: '',
                },
                {
                    id: 'verifying',
                    title: 'Verifying signatures',
                    text: '`X-Tidepool-Signature` is `sha256=` followed by the hex HMAC-SHA256 of the raw body. Compare it in constant time.',
                    js: `import crypto from 'node:crypto'

const expected = 'sha256=' + crypto
  .createHmac('sha256', process.env.TIDEPOOL_WEBHOOK_SECRET)
  .update(rawBody)
  .digest('hex')

const signature = req.headers['x-tidepool-signature'] ?? ''
const valid = signature.length === expected.length &&
  crypto.timingSafeEqual(Buffer.from(expected), Buffer.from(signature))`,
                    jsTitle: 'Node.js',
                    curl: '',
                },
            ],
        },

        mcp: {
            id: 'mcp',
            title: 'MCP',
            intro: `Agents manage this project through the MCP server at \`${mcpUrl}\`: tables, rows, vector search, SQL, functions, secrets, webhooks, buckets and users. Give the agent a project token with the scopes it needs.`,
            examples: [
                {
                    id: 'claude-code',
                    title: 'Claude Code',
                    text: 'Add the server once; the tools are available in the next session.',
                    js: `claude mcp add --transport http tidepool ${mcpUrl} \\
  --header "Authorization: Bearer YOUR_PROJECT_TOKEN"`,
                    jsLang: 'bash',
                    jsTitle: 'Terminal',
                    curl: '',
                },
                {
                    id: 'cursor',
                    title: 'Cursor and other clients',
                    text: 'Any client that speaks Streamable HTTP can connect. The MCP page has setups for more clients.',
                    js: `{
  "mcpServers": {
    "tidepool": {
      "url": "${mcpUrl}",
      "headers": { "Authorization": "Bearer YOUR_PROJECT_TOKEN" }
    }
  }
}`,
                    jsLang: 'json',
                    jsTitle: '.cursor/mcp.json',
                    curl: '',
                },
                {
                    id: 'raw',
                    title: 'Calling it directly',
                    text: 'The server speaks JSON-RPC over HTTP POST, so curl can list its tools.',
                    js: `curl -X POST '${mcpUrl}' \\
  -H "Authorization: Bearer YOUR_PROJECT_TOKEN" \\
  -H "Content-Type: application/json" \\
  -H "Accept: application/json, text/event-stream" \\
  -d '{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}'`,
                    jsLang: 'bash',
                    jsTitle: 'Terminal',
                    curl: '',
                },
            ],
        },
    };
}
