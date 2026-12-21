import type { Column, Table } from '@/types';

/** Context for generated snippets: the public URL, project ref and the key to show. */
export interface DocContext {
    url: string;
    ref: string;
    /** The literal key (anon) or a shell variable such as $TIDEPOOL_SERVICE_KEY. */
    key: string;
    /** For JS: the expression that holds the key. */
    jsKey: string;
    service: boolean;
}

export interface Example {
    id: string;
    title: string;
    /** Markdown: one or two sentences. */
    text: string;
    /** Code for the JavaScript toggle (may be another language, see jsLang). Empty for text-only sections. */
    js: string;
    /** Code for the cURL toggle. Falls back to `js` when empty. */
    curl: string;
    /** The scope this call needs, shown as a badge. */
    scope?: string;
    /** Override the highlighting language / title of either variant. */
    jsLang?: string;
    jsTitle?: string;
    curlLang?: string;
    curlTitle?: string;
}

const q = (s: string) => `'${s.replace(/'/g, "\\'")}'`;

function auth(ctx: DocContext): string {
    return `-H "Authorization: Bearer ${ctx.key}"`;
}

function rest(ctx: DocContext, table: string, query = ''): string {
    return `${ctx.url}/rest/v1/${ctx.ref}/${table}${query ? `?${query}` : ''}`;
}

/** A plausible example value for a column, as a JS literal. */
export function sample(c: Column, i = 0): unknown {
    const n = c.name.toLowerCase();
    // Respect the column's validation rules so examples don't fail them.
    const rules = c.rules ?? [];
    const listed = rules.find((r) => r.startsWith('in:'));
    if (listed) {
        const values = listed.slice(3).split(',');
        const v = values[i % values.length] ?? values[0] ?? '';
        return c.kind === 'integer' || c.kind === 'real' || c.kind === 'numeric' ? Number(v) : v;
    }
    if (rules.includes('email')) return i ? 'grace@example.com' : 'ada@example.com';
    if (rules.includes('url')) return 'https://example.com';
    if (rules.includes('uuid')) return '5f1c3a52-8f0e-4a8b-9c1d-2e7f6b3a9d10';
    if (rules.includes('alpha_dash') || rules.includes('lowercase')) return i ? 'second-post' : 'hello-world';
    switch (c.kind) {
        case 'integer':
            return n.endsWith('_id') ? 1 : 42 + i;
        case 'real':
        case 'numeric':
            return 19.99;
        case 'boolean':
            return i % 2 === 0;
        case 'json':
            return { tags: ['news'], featured: true };
        case 'datetime':
            return '2026-12-21T09:30:00Z';
        case 'date':
            return '2026-12-21';
        case 'uuid':
            return '5f1c3a52-8f0e-4a8b-9c1d-2e7f6b3a9d10';
        case 'vector':
            return Array.from({ length: Math.min(c.dimensions ?? 3, 3) }, (_, k) => +(0.1 * (k + 1)).toFixed(1));
        case 'blob':
            return null;
        default:
            if (n.includes('email')) return i ? 'grace@example.com' : 'ada@example.com';
            if (n.includes('name')) return i ? 'Grace Hopper' : 'Ada Lovelace';
            if (n.includes('title')) return i ? 'Second post' : 'Hello world';
            if (n.includes('status')) return 'published';
            if (n.includes('url')) return 'https://example.com';
            return i ? 'another value' : 'some text';
    }
}

function literal(v: unknown): string {
    if (typeof v === 'string') return q(v);
    return JSON.stringify(v);
}

/** Columns a client would normally send on insert (never hidden or read-only ones). */
export function writableColumns(t: Table): Column[] {
    return t.columns.filter(
        (c) =>
            !c.hidden &&
            !c.read_only &&
            !c.owner &&
            !c.auto &&
            !(c.primary_key && (c.kind === 'integer' || c.default !== null)) &&
            c.default === null &&
            c.kind !== 'blob',
    );
}

/** The table as clients see it: hidden columns are never returned to anon keys or end users. */
export function clientTable(t: Table): Table {
    return { ...t, columns: t.columns.filter((c) => !c.hidden) };
}

function record(t: Table, i = 0, opts: { vectorVar?: boolean } = {}): { js: string; json: Record<string, unknown> } {
    const cols = writableColumns(t).slice(0, 6);
    const json: Record<string, unknown> = {};
    const parts: string[] = [];
    for (const c of cols) {
        const v = sample(c, i);
        json[c.name] = v;
        parts.push(`${c.name}: ${c.kind === 'vector' && opts.vectorVar ? 'embedding' : literal(v)}`);
    }
    return { js: parts.length ? `{ ${parts.join(', ')} }` : '{}', json };
}

function pk(t: Table): Column | undefined {
    return t.columns.find((c) => c.primary_key) ?? t.columns[0];
}

function textColumn(t: Table): Column | undefined {
    return t.columns.find((c) => c.kind === 'text' && !c.primary_key);
}

export function vectorColumn(t: Table): Column | undefined {
    return t.columns.find((c) => c.kind === 'vector');
}

function jsonBody(v: unknown): string {
    return JSON.stringify(v).replace(/'/g, "'\\''");
}


/** The body of a JSON request for curl. Vector values become $EMBEDDING via jq, so the example stays runnable. */
function curlJson(
    method: string,
    url: string,
    ctx: DocContext,
    body: Record<string, unknown> | Record<string, unknown>[],
    vectorCols: string[],
): string {
    const rows = Array.isArray(body) ? body : [body];
    const hasVector = vectorCols.length > 0 && rows.some((r) => vectorCols.some((c) => c in r));
    if (!hasVector) {
        return `curl -X ${method} '${url}' \\
  ${auth(ctx)} \\
  -H "Content-Type: application/json" \\
  -d '${jsonBody(body)}'`;
    }
    const toJq = (r: Record<string, unknown>) =>
        `{${Object.entries(r)
            .map(([k, v]) => `"${k}": ${vectorCols.includes(k) ? '$embedding' : JSON.stringify(v)}`)
            .join(', ')}}`;
    const expr = Array.isArray(body) ? `[${rows.map(toJq).join(', ')}]` : toJq(rows[0]!);
    return `# EMBEDDING holds a JSON array of numbers from your embedding model
jq -n --argjson embedding "$EMBEDDING" '${expr.replace(/'/g, "'\\''")}' |
curl -X ${method} '${url}' \\
  ${auth(ctx)} \\
  -H "Content-Type: application/json" \\
  -d @-`;
}

/** Task-oriented sections for one table, in reading order. */
export function tableExamples(full: Table, ctx: DocContext): Example[] {
    const t = clientTable(full);
    const name = t.name;
    const id = pk(full);
    const idName = id?.name ?? 'id';
    const idVal = id ? sample(id) : 1;
    const text = textColumn(t);
    const firstCols = t.columns
        .slice(0, 3)
        .map((c) => c.name)
        .join(',');
    const isView = t.type === 'view';
    const vec = vectorColumn(t);
    const vectorCols = t.columns.filter((c) => c.kind === 'vector').map((c) => c.name);
    const out: Example[] = [];

    out.push({
        id: 'reading-rows',
        title: 'Reading rows',
        text: `\`select\` returns up to 100 rows by default and at most 1000. Values come back as JSON: booleans as \`true\`/\`false\`, JSON columns as objects${vec ? ', vectors as arrays of numbers' : ''}.`,
        js: `const { data, error } = await tp
  .from('${name}')
  .select('*')`,
        curl: `curl '${rest(ctx, name)}' \\
  ${auth(ctx)}`,
        scope: 'data:read',
    });

    out.push({
        id: 'selecting-columns',
        title: 'Selecting columns',
        text: 'Pass a comma-separated list to return only those columns.',
        js: `const { data, error } = await tp
  .from('${name}')
  .select('${firstCols}')`,
        curl: `curl '${rest(ctx, name, `select=${firstCols}`)}' \\
  ${auth(ctx)}`,
        scope: 'data:read',
    });

    const cmpCol = t.columns.find((c) => ['integer', 'real', 'numeric', 'datetime', 'date'].includes(c.kind)) ?? id;
    const cmpVal = cmpCol ? sample(cmpCol) : 1;
    out.push({
        id: 'filtering',
        title: 'Filtering',
        text: 'Filters are `column=operator.value` pairs: `eq`, `neq`, `gt`, `gte`, `lt`, `lte`, `like`, `ilike`, `is` and `in`. Several filters combine with AND.',
        js: `const { data, error } = await tp
  .from('${name}')
  .select('*')
  .gte('${cmpCol?.name ?? idName}', ${literal(cmpVal)})${text ? `\n  .neq('${text.name}', ${literal(sample(text, 1))})` : ''}`,
        curl: `curl '${rest(ctx, name, `${cmpCol?.name ?? idName}=gte.${encodeURIComponent(String(cmpVal))}${text ? `&${text.name}=neq.${encodeURIComponent(String(sample(text, 1)))}` : ''}`)}' \\
  ${auth(ctx)}`,
        scope: 'data:read',
    });

    if (text) {
        const word = String(sample(text)).split(' ')[0]!.toLowerCase();
        out.push({
            id: 'pattern-matching',
            title: 'Pattern matching',
            text: '`ilike` matches case-insensitively and `like` case-sensitively. Use `%` (or `*`) as the wildcard.',
            js: `const { data, error } = await tp
  .from('${name}')
  .select('*')
  .ilike('${text.name}', '%${word}%')`,
            curl: `curl '${rest(ctx, name, `${text.name}=ilike.*${word}*`)}' \\
  ${auth(ctx)}`,
            scope: 'data:read',
        });
    }

    const nullable = t.columns.find((c) => !c.not_null && !c.primary_key) ?? text ?? id;
    const intId = !id || id.kind === 'integer';
    const listJs = intId ? '[1, 2, 3]' : `[${literal(idVal)}]`;
    const listQs = intId ? '(1,2,3)' : `(${encodeURIComponent(String(idVal))})`;
    out.push({
        id: 'lists-and-null',
        title: 'Lists, NULL and negation',
        text: '`in` matches any value in a list, `is` checks for NULL, true or false, and `not` negates any operator.',
        js: `const { data, error } = await tp
  .from('${name}')
  .select('*')
  .in('${idName}', ${listJs})
  .not('${nullable?.name ?? idName}', 'is', null)`,
        curl: `curl '${rest(ctx, name, `${idName}=in.${listQs}&${nullable?.name ?? idName}=not.is.null`)}' \\
  ${auth(ctx)}`,
        scope: 'data:read',
    });

    out.push({
        id: 'fetching-one-row',
        title: 'Fetching one row',
        text: '`single()` resolves to an object and errors unless exactly one row matches; `maybeSingle()` resolves to `null` when nothing matches.',
        js: `const { data: row, error } = await tp
  .from('${name}')
  .select('*')
  .eq('${idName}', ${literal(idVal)})
  .single()`,
        curl: `curl '${rest(ctx, name, `${idName}=eq.${encodeURIComponent(String(idVal))}&limit=1`)}' \\
  ${auth(ctx)}`,
        scope: 'data:read',
    });

    out.push({
        id: 'paginating',
        title: 'Paginating with a count',
        text: "`range(from, to)` is 0-based and inclusive. With `count: 'exact'` you also get the number of matching rows; over HTTP it arrives in the `X-Total-Count` header.",
        js: `const { data, count, error } = await tp
  .from('${name}')
  .select('*', { count: 'exact' })
  .order('${idName}', { ascending: false })
  .range(0, 24)`,
        curl: `curl -i '${rest(ctx, name, `order=${idName}.desc&limit=25&offset=0&count=exact`)}' \\
  ${auth(ctx)}

# X-Total-Count: 1234
# Content-Range: 0-24/1234`,
        scope: 'data:read',
    });

    if (!isView) {
        const one = record(t, 0, { vectorVar: true });
        const two = record(t, 1, { vectorVar: true });
        const embed = vec ? `const embedding = await embed('…') // ${vec.dimensions} numbers\n\n` : '';
        out.push({
            id: 'inserting-rows',
            title: 'Inserting rows',
            text: 'Send one object or an array. You get the stored rows back, with generated ids and defaults filled in.',
            js: `${embed}const { data, error } = await tp
  .from('${name}')
  .insert(${one.js})`,
            curl: curlJson('POST', rest(ctx, name), ctx, record(t, 0).json, vectorCols),
            scope: 'data:write',
        });
        out.push({
            id: 'inserting-many',
            title: 'Inserting many rows',
            text: 'All rows go in one transaction: if a hook rejects one, none are stored.',
            js: `const { data, error } = await tp.from('${name}').insert([
  ${one.js},
  ${two.js},
])`,
            curl: curlJson('POST', rest(ctx, name), ctx, [record(t, 0).json, record(t, 1).json], vectorCols),
            scope: 'data:write',
        });

        const upd = writableColumns(t).find((c) => c.kind !== 'vector' && !c.primary_key) ?? text;
        const updVal = upd ? sample(upd, 1) : 'value';
        out.push({
            id: 'updating-rows',
            title: 'Updating rows',
            text: 'Updates every row that matches the filters and returns them. At least one filter is required.',
            js: `const { data, error } = await tp
  .from('${name}')
  .update({ ${upd?.name ?? 'column'}: ${literal(updVal)} })
  .eq('${idName}', ${literal(idVal)})`,
            curl: curlJson(
                'PATCH',
                rest(ctx, name, `${idName}=eq.${encodeURIComponent(String(idVal))}`),
                ctx,
                { [upd?.name ?? 'column']: updVal },
                [],
            ),
            scope: 'data:write',
        });

        out.push({
            id: 'deleting-rows',
            title: 'Deleting rows',
            text: 'Deletes every row that matches the filters and returns the deleted rows. At least one filter is required, so a table cannot be emptied by accident.',
            js: `const { data, error } = await tp
  .from('${name}')
  .delete()
  .eq('${idName}', ${literal(idVal)})`,
            curl: `curl -X DELETE '${rest(ctx, name, `${idName}=eq.${encodeURIComponent(String(idVal))}`)}' \\
  ${auth(ctx)}`,
            scope: 'data:write',
        });
    }

    if (vec) {
        const dims = vec.dimensions ?? 3;
        const others = t.columns
            .filter((c) => c.kind !== 'vector')
            .slice(0, 3)
            .map((c) => c.name)
            .join(',');
        out.push({
            id: 'vector-search',
            title: 'Vector search',
            text: `\`nearest\` returns the \`k\` rows whose \`${vec.name}\` is closest to a ${dims}-number vector, nearest first, each with a \`_distance\`. Metrics are \`cosine\` (default), \`l2\` and \`dot\`; chained filters narrow the candidates.`,
            js: `const queryVector = await embed('what is a tidepool?') // ${dims} numbers

const { data, error } = await tp
  .from('${name}')
  .nearest('${vec.name}', queryVector, { k: 5, metric: 'cosine' })${others ? `\n  .select('${others}')` : ''}`,
            curl: `# EMBEDDING holds a JSON array of ${dims} numbers
jq -n --argjson v "$EMBEDDING" '{"column": "${vec.name}", "vector": $v, "k": 5, "metric": "cosine"${others ? `, "select": "${others}"` : ''}}' |
curl -X POST '${rest(ctx, name)}/nearest' \\
  ${auth(ctx)} \\
  -H "Content-Type: application/json" \\
  -d @-`,
            scope: 'data:read',
        });
    }

    const wsUrl = `${ctx.url.replace(/^http/, 'ws')}/realtime/v1/${ctx.ref}`;
    out.push({
        id: 'listening-to-changes',
        title: 'Listening to changes',
        text: `Every committed insert, update and delete on \`${name}\` arrives over a WebSocket, whether it came from REST, SQL, a function or an agent. Writes made with raw SQL arrive as one change with a \`count\` and no record.`,
        js: `const channel = tp
  .channel('${name}')
  .on('change', { table: '${name}', event: '*' }, (change) => {
    console.log(change.type, change.record, change.old_record)
  })
  .subscribe()

// Later: tp.removeChannel(channel)`,
        curl: `websocat '${wsUrl}?apikey=${ctx.key}'

{"type":"subscribe","id":"s1","table":"${name}","events":["INSERT","UPDATE","DELETE"]}
# ← {"type":"ack","id":"s1"}
# ← {"type":"change","id":"s1","change":{"table":"${name}","type":"INSERT","record":{…}}}`,
        curlTitle: 'WebSocket',
        scope: 'realtime',
    });

    return out;
}
