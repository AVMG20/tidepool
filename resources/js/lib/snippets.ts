/** Copy-paste snippets shared by the Connect dialog, Overview, API reference and MCP pages. */

export interface ConnectInfo {
    url: string;
    ref: string;
    anonKey: string;
    /** A real table to use in examples; without one, examples show a placeholder. */
    table?: string | null;
}

function from(info: ConnectInfo): string {
    return info.table ? `'${info.table}'` : `'your_table' /* replace with one of your tables */`;
}

/** Saves the client, with its types, into the app's source folder. */
export function sdkDownload(url: string): string {
    return `curl -O ${url}/sdk/tidepool.js \\
  -O ${url}/sdk/tidepool.d.ts`;
}

export function envFile({ url, ref, anonKey }: ConnectInfo): string {
    return `TIDEPOOL_URL=${url}
TIDEPOOL_REF=${ref}
TIDEPOOL_ANON_KEY=${anonKey || 'tp_anon_...'}`;
}

export function jsClient(info: ConnectInfo): string {
    const { url, ref, anonKey } = info;
    return `import { createClient } from './tidepool.js'

const tp = createClient(
  '${url}',
  '${ref}',
  '${anonKey || 'tp_anon_...'}'
)

const { data, error } = await tp.from(${from(info)}).select('*').limit(10)`;
}

export function esmImport(info: ConnectInfo): string {
    const { url, ref, anonKey } = info;
    return `<script type="module">
  import { createClient } from '${url}/sdk/tidepool.js'

  const tp = createClient('${url}', '${ref}', '${anonKey || 'tp_anon_...'}')
  const { data } = await tp.from(${from(info)}).select('*')
  console.log(data)
</script>`;
}

export function curlSelect({ url, ref, anonKey, table: own }: ConnectInfo, table = own ?? '<table>'): string {
    return `curl '${url}/rest/v1/${ref}/${table}?select=*&limit=10' \\
  -H "Authorization: Bearer ${anonKey || 'tp_anon_...'}"`;
}

export function mcpUrl(url: string, ref?: string): string {
    return ref ? `${url}/mcp/${ref}` : `${url}/mcp`;
}

export function claudeMcp(url: string, token = 'YOUR_TOKEN'): string {
    return `claude mcp add --transport http tidepool ${url} \\
  --header "Authorization: Bearer ${token}"`;
}

export function cursorMcp(url: string, token = 'YOUR_TOKEN'): string {
    return JSON.stringify(
        { mcpServers: { tidepool: { url, headers: { Authorization: `Bearer ${token}` } } } },
        null,
        2,
    );
}

export function vscodeMcp(url: string, token = 'YOUR_TOKEN'): string {
    return JSON.stringify(
        { servers: { tidepool: { type: 'http', url, headers: { Authorization: `Bearer ${token}` } } } },
        null,
        2,
    );
}

export function genericMcp(url: string, token = 'YOUR_TOKEN'): string {
    return JSON.stringify(
        {
            mcpServers: {
                tidepool: {
                    command: 'npx',
                    args: ['-y', 'mcp-remote', url, '--header', `Authorization:Bearer ${token}`],
                },
            },
        },
        null,
        2,
    );
}

export interface AgentInfo {
    url: string;
    ref: string;
    name: string;
    anonKey?: string | null;
}

/** A prompt to paste into any agent: where the docs are and which project to use. */
export function agentPrompt({ url, ref, name, anonKey }: AgentInfo): string {
    return `Use Tidepool as the backend for this app. Read ${url}/skill.md first and follow its links when you need more.

Project "${name}": ref ${ref}, API URL ${url}, anon key ${anonKey || '<anon key>'}.
MCP server: ${url}/mcp/${ref} (ask me for a project service key if you aren't connected yet).`;
}

/** A section for the app repo's AGENTS.md or CLAUDE.md, so every session knows. */
export function agentsMd({ url, ref, name, anonKey }: AgentInfo): string {
    return `## Backend: Tidepool

This app's backend is the Tidepool project "${name}" (ref \`${ref}\`) at ${url}.

- Read ${url}/skill.md before changing tables, auth, hooks or code that talks to the backend.
- MCP server: ${url}/mcp/${ref} for tables, rows, hooks, functions and users.
- Frontend: \`createClient('${url}', '${ref}', '${anonKey || '<anon key>'}')\` from \`${url}/sdk/tidepool.js\` (download it next to your code, with \`tidepool.d.ts\`).
- Business rules and who may read what live in Tidepool hooks (Go), not in the frontend.`;
}

/** Installs the Tidepool skill for Claude Code. */
export function skillInstall(url: string): string {
    return `mkdir -p ~/.claude/skills/tidepool && \\
  curl -fsSL ${url}/skill.md -o ~/.claude/skills/tidepool/SKILL.md`;
}
