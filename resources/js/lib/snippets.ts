/** Copy-paste snippets shared by the Connect dialog, Overview, API docs and MCP pages. */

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

export const npmInstall = 'npm install @tidepool/js';

export function envFile({ url, ref, anonKey }: ConnectInfo): string {
    return `TIDEPOOL_URL=${url}
TIDEPOOL_REF=${ref}
TIDEPOOL_ANON_KEY=${anonKey || 'tp_anon_...'}`;
}

export function jsClient(info: ConnectInfo): string {
    const { url, ref, anonKey } = info;
    return `import { createClient } from '@tidepool/js'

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
