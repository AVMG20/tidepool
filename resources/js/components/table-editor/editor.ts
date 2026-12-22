import type { Column, ColumnDef, Kind, Table } from '@/types';

export type RowData = Record<string, unknown>;

export interface FilterRule {
    id: number;
    column: string;
    op: FilterOp;
    value: string;
}

export type FilterOp = 'eq' | 'neq' | 'gt' | 'gte' | 'lt' | 'lte' | 'like' | 'ilike' | 'is' | 'in';

export const FILTER_OPS: { value: FilterOp; label: string; hint: string }[] = [
    { value: 'eq', label: 'equals', hint: '=' },
    { value: 'neq', label: 'not equal', hint: '<>' },
    { value: 'gt', label: 'greater than', hint: '>' },
    { value: 'gte', label: 'greater or equal', hint: '>=' },
    { value: 'lt', label: 'less than', hint: '<' },
    { value: 'lte', label: 'less or equal', hint: '<=' },
    { value: 'like', label: 'like', hint: 'case-sensitive, % wildcard' },
    { value: 'ilike', label: 'ilike', hint: 'case-insensitive, % wildcard' },
    { value: 'is', label: 'is', hint: 'null, true or false' },
    { value: 'in', label: 'in list', hint: 'comma separated' },
];

export interface SortRule {
    column: string;
    ascending: boolean;
}

export const KIND_INFO: Record<Kind, string> = {
    text: 'Variable-length text',
    integer: 'Whole numbers (64-bit)',
    real: 'Floating point numbers',
    numeric: 'Numbers with SQLite numeric affinity',
    boolean: 'true or false (stored as 0/1)',
    json: 'Any JSON value, stored as text',
    datetime: 'ISO 8601 timestamp (UTC)',
    date: 'Calendar date, YYYY-MM-DD',
    uuid: 'UUID string',
    blob: 'Raw bytes',
    vector: 'F32_BLOB(n) embedding for similarity search',
};

export function primaryKey(table: Table): string[] {
    return table.columns.filter((c) => c.primary_key && !c.secret).map((c) => c.name);
}

/** Whether rows of this table can be edited in the grid. */
export function isEditable(table: Table): boolean {
    return table.type !== 'view' && !table.system && primaryKey(table).length > 0;
}

/** Whether the table mirrors end users (the users table): its rows come and go with them. */
export function isUsersTable(table: Table): boolean {
    return table.columns.some((c) => c.system);
}

/** The end user a row belongs to, in the tables that hold users or their sessions and accounts. */
export function userOf(table: Table, row: RowData): UserRef | null {
    const id = isUsersTable(table) || table.name === '_tp_users' ? row.id : table.system ? row.user_id : null;
    return typeof id === 'string' ? { id, label: typeof row.email === 'string' && row.email ? row.email : id } : null;
}

export interface UserRef {
    id: string;
    label: string;
}

/** Reads the filters of a link to a table, written like the REST API's: ?user_id=eq.123 */
export function filtersFrom(url: string, table: Table | null): FilterRule[] {
    const rules: FilterRule[] = [];
    for (const [column, condition] of new URLSearchParams(url.split('?')[1] ?? '')) {
        const dot = condition.indexOf('.');
        const op = FILTER_OPS.find((o) => o.value === condition.slice(0, dot))?.value;
        if (op && table?.columns.some((c) => c.name === column && !c.secret)) {
            rules.push({ id: nextId(), column, op, value: condition.slice(dot + 1) });
        }
    }
    return rules;
}

/** Profile columns the Table Editor offers to add to the users table in one go. */
export const COMMON_USER_FIELDS: ColumnDef[] = [
    { name: 'first_name', type: 'text', rules: ['nullable', 'string', 'max:100'] },
    { name: 'last_name', type: 'text', rules: ['nullable', 'string', 'max:100'] },
    { name: 'username', type: 'text', unique: true, rules: ['nullable', 'alpha_dash', 'min:3', 'max:30'] },
    { name: 'phone', type: 'text', rules: ['nullable', 'string', 'max:30'] },
    { name: 'bio', type: 'text', rules: ['nullable', 'string', 'max:1000'] },
    { name: 'locale', type: 'text', rules: ['nullable', 'string', 'max:20'] },
    { name: 'role', type: 'text', not_null: true, default: 'member', read_only: true },
];

/** Turns a column's stored SQL default into the friendly form the API accepts. */
export function friendlyDefault(value: string | null | undefined, auto?: Column['auto']): string | null {
    if (auto) return `${auto}()`;
    if (value === null || value === undefined) return null;
    const v = value.trim().replace(/^\((.*)\)$/s, '$1').trim();
    if (/strftime\(.*'now'\)/i.test(v) || /^current_timestamp$/i.test(v) || /date\('now'\)/i.test(v)) return 'now()';
    if (/uuid7_str\(\)/i.test(v)) return 'uuid7()';
    if (/uuid4_str\(\)|gen_random_uuid/i.test(v)) return 'uuid()';
    if (/^'.*'$/s.test(v)) return v.slice(1, -1).replace(/''/g, "'");
    return v;
}

/** Columns that the database fills in when an insert leaves them out. */
export function isAutoFilled(c: Column): boolean {
    return !!c.auto || c.default !== null || (c.primary_key && c.kind === 'integer');
}

/** Converts what the user typed into the JSON value the REST API expects. Throws with a message on bad input. */
export function parseInput(kind: Kind, raw: string): unknown {
    const s = raw;
    switch (kind) {
        case 'integer': {
            const t = s.trim();
            if (!/^-?\d+$/.test(t)) throw new Error('Enter a whole number');
            // Beyond 2^53 a JS number would round, so send the digits; SQLite stores them as an integer.
            return Number.isSafeInteger(Number(t)) ? Number(t) : t;
        }
        case 'real':
        case 'numeric': {
            const n = Number(s.trim());
            if (s.trim() === '' || !Number.isFinite(n)) throw new Error('Enter a number');
            return n;
        }
        case 'boolean': {
            const t = s.trim().toLowerCase();
            if (['true', 't', '1', 'yes'].includes(t)) return true;
            if (['false', 'f', '0', 'no'].includes(t)) return false;
            throw new Error('Enter true or false');
        }
        case 'json': {
            try {
                return JSON.parse(s);
            } catch (e) {
                throw new Error(`Invalid JSON: ${(e as Error).message}`);
            }
        }
        case 'vector': {
            let v: unknown;
            try {
                v = JSON.parse(s);
            } catch {
                throw new Error('A vector is a JSON array of numbers, like [0.1, 0.2]');
            }
            if (!Array.isArray(v) || !v.every((x) => typeof x === 'number')) {
                throw new Error('A vector is a JSON array of numbers, like [0.1, 0.2]');
            }
            return v;
        }
        default:
            return s;
    }
}

/** The editable text form of a value. */
export function toInput(kind: Kind, value: unknown): string {
    if (value === null || value === undefined) return '';
    if (kind === 'json' || kind === 'vector' || typeof value === 'object') {
        return JSON.stringify(value, null, kind === 'vector' ? 0 : 2);
    }
    return String(value);
}

/** Compact cell display. */
export function display(c: Column, value: unknown): string {
    if (value === null || value === undefined) return 'NULL';
    if (c.kind === 'vector' && Array.isArray(value)) {
        const head = value
            .slice(0, 4)
            .map((n) => +(n as number).toFixed(3))
            .join(', ');
        return `[${head}${value.length > 4 ? ', …' : ''}]`;
    }
    if (typeof value === 'object') return JSON.stringify(value);
    if (typeof value === 'string' && value.length > 200) return value.slice(0, 200) + '…';
    return String(value);
}

export function needsPopover(kind: Kind): boolean {
    return kind === 'json' || kind === 'vector';
}

export function nowISO(kind: Kind): string {
    const iso = new Date().toISOString();
    return kind === 'date' ? iso.slice(0, 10) : iso;
}

/** A ColumnDef for an existing column (used when editing). */
export function toDef(c: Column): ColumnDef {
    return {
        name: c.name,
        type: c.kind,
        dimensions: c.kind === 'vector' ? c.dimensions : undefined,
        not_null: c.not_null,
        default: friendlyDefault(c.default, c.auto),
        primary_key: c.primary_key,
        unique: c.unique,
        references: c.references,
    };
}

export const DEFAULT_PRESETS: { label: string; value: string; kinds?: Kind[]; hint?: string }[] = [
    { label: 'NULL', value: 'null' },
    { label: 'now()', value: 'now()', kinds: ['datetime', 'date', 'text'], hint: 'The time of the insert, unless the client sends a value.' },
    { label: 'created()', value: 'created()', kinds: ['datetime', 'date'], hint: 'Set on insert. Clients cannot change it.' },
    { label: 'updated()', value: 'updated()', kinds: ['datetime', 'date'], hint: 'Set on insert and on every update. Clients cannot change it.' },
    { label: 'uuid()', value: 'uuid()', kinds: ['uuid', 'text'], hint: 'A random UUIDv4.' },
    { label: 'uuid7()', value: 'uuid7()', kinds: ['uuid', 'text'], hint: 'A time-ordered UUIDv7: sorts by creation time.' },
    { label: 'true', value: 'true', kinds: ['boolean'] },
    { label: 'false', value: 'false', kinds: ['boolean'] },
    { label: '0', value: '0', kinds: ['integer', 'real', 'numeric'] },
    { label: "'{}'", value: '{}', kinds: ['json'] },
    { label: "'[]'", value: '[]', kinds: ['json'] },
];

export const ON_DELETE = ['NO ACTION', 'CASCADE', 'SET NULL', 'RESTRICT', 'SET DEFAULT'];

let seq = 0;
export const nextId = () => ++seq;
