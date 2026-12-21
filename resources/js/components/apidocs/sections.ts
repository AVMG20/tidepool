import type { DocContext, Example } from './examples';

export interface GuideSection {
    id: string;
    title: string;
    /** Markdown: one or two sentences under the title. */
    intro: string;
    /** The matching guide in the public docs. */
    guide: { label: string; href: string };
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

/** The Authentication page: this project's keys and auth endpoints. Product guides live in the public docs. */
export function authenticationSection(ctx: DocContext): GuideSection {
    const base = ctx.url;
    const ref = ctx.ref;

    return {
        id: 'authentication',
        title: 'Authentication',
        guide: { label: 'Auth guide', href: '/docs/auth' },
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
                js: `import { createClient } from './tidepool.js'

const tp = createClient('${base}', '${ref}', ${ctx.jsKey})`,
                curl: `curl '${base}/rest/v1/${ref}/todos' \\
  ${auth(ctx)}`,
            },
            {
                id: 'endpoints',
                title: 'Auth endpoints',
                text: `End users of this project sign up and sign in at these endpoints with the anon key. See the [Auth guide](/docs/auth) for sessions, refresh tokens and profiles.

| Method | Path | What it does |
| --- | --- | --- |
| \`POST\` | \`/auth/v1/${ref}/signup\` | Create a user and sign them in |
| \`POST\` | \`/auth/v1/${ref}/token\` | Sign in with email and password, or refresh a session |
| \`GET\` | \`/auth/v1/${ref}/user\` | The signed-in user |
| \`PUT\` | \`/auth/v1/${ref}/user\` | Update the signed-in user |
| \`POST\` | \`/auth/v1/${ref}/logout\` | Revoke the session |`,
                js: '',
                curl: '',
            },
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
    };
}
