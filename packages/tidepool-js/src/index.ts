/**
 * @tidepool/js: the JavaScript client for Tidepool.
 *
 * One client per project. Every method resolves to `{ data, error }` and never
 * throws for API or network errors. Query builders are thenable, so you can
 * `await` them directly or call `.then()`.
 */

// ---------------------------------------------------------------------------
// Shared types
// ---------------------------------------------------------------------------

/** A JSON-ish row as returned by the REST API. */
export type Row = Record<string, unknown>;

/** The error every call resolves with when something goes wrong. */
export interface TidepoolError {
    /** A machine-readable code such as `not_found`, `invalid`, `unauthorized` or `network_error`. */
    code: string;
    /** A human-readable message. */
    message: string;
    /** The HTTP status, or 0 when the request never reached the server. */
    status: number;
    /** For SQL errors: the 0-based index of the statement that failed. */
    statement_index?: number;
    /** Extra details from the server (for SQL, the results of the statements that ran). */
    details?: unknown;
    /** For `validation_failed` (422): the failed rules, field by field. */
    fields?: Record<string, string[]>;
    /** For `429 Too Many Requests`: seconds to wait before trying again (from `Retry-After`). */
    retry_after?: number;
}

export interface Success<T> {
    data: T;
    error: null;
    count: number | null;
    status: number;
}

export interface Failure {
    data: null;
    error: TidepoolError;
    count: null;
    status: number;
}

/** What every Tidepool call resolves to. Check `error` before using `data`. */
export type Result<T> = Success<T> | Failure;

/** Anything that behaves like `localStorage`. */
export interface StorageLike {
    getItem(key: string): string | null;
    setItem(key: string, value: string): void;
    removeItem(key: string): void;
}

export interface ClientOptions {
    /** Extra headers sent with every HTTP request. */
    headers?: Record<string, string>;
    /** A custom fetch implementation (defaults to `globalThis.fetch`). */
    fetch?: typeof fetch;
    auth?: {
        /** Keep the session across page loads. Defaults to true when `localStorage` exists. */
        persistSession?: boolean;
        /** The storage key for the session. Defaults to `tidepool.auth.<ref>`. */
        storageKey?: string;
        /** Where to persist the session. Defaults to `localStorage`. */
        storage?: StorageLike;
    };
    realtime?: {
        /** Override the WebSocket URL (defaults to `ws(s)://<host>/realtime/v1/<ref>`). */
        url?: string;
        /** A WebSocket implementation for runtimes without a global one. */
        WebSocket?: WebSocketConstructor;
        /** How often to ping the server, in milliseconds. Default 25000. */
        heartbeatIntervalMs?: number;
        /** The longest wait between reconnect attempts, in milliseconds. Default 30000. */
        maxReconnectDelayMs?: number;
    };
}

type WebSocketConstructor = new (url: string, protocols?: string | string[]) => WebSocket;

// ---------------------------------------------------------------------------
// HTTP plumbing
// ---------------------------------------------------------------------------

function ok<T>(data: T, status: number, count: number | null = null): Success<T> {
    return { data, error: null, count, status };
}

function fail(error: Partial<TidepoolError> & { message: string }, status = error.status ?? 0): Failure {
    return {
        data: null,
        error: { code: error.code ?? codeForStatus(status), message: error.message, status, ...pick(error) },
        count: null,
        status,
    };
}

function pick(e: Partial<TidepoolError>): Partial<TidepoolError> {
    const out: Partial<TidepoolError> = {};
    if (e.statement_index !== undefined) out.statement_index = e.statement_index;
    if (e.details !== undefined) out.details = e.details;
    if (e.fields !== undefined) out.fields = e.fields;
    if (e.retry_after !== undefined) out.retry_after = e.retry_after;
    return out;
}

function codeForStatus(status: number): string {
    if (status === 0) return 'network_error';
    if (status === 400) return 'bad_request';
    if (status === 401) return 'unauthorized';
    if (status === 403) return 'forbidden';
    if (status === 404) return 'not_found';
    if (status === 409) return 'conflict';
    if (status === 422) return 'invalid';
    if (status === 429) return 'rate_limited';
    return status >= 500 ? 'server_error' : 'error';
}

/** Reads `{"error": {code, message}}` (or any other body) into a TidepoolError. */
async function errorFrom(res: Response): Promise<Failure> {
    const failure = await failureFrom(res);
    const retryAfter = Number(res.headers.get('Retry-After'));
    if (res.status === 429 && retryAfter > 0) failure.error.retry_after = retryAfter;
    return failure;
}

async function failureFrom(res: Response): Promise<Failure> {
    const body = await readBody(res);
    if (body && typeof body === 'object' && 'error' in body) {
        const e = (body as { error: unknown }).error;
        if (e && typeof e === 'object') {
            const { code, message, statement_index, fields, ...rest } = e as Record<string, unknown>;
            const details = 'results' in (body as object) ? { results: (body as unknown as { results: unknown }).results } : rest;
            return fail(
                {
                    code: typeof code === 'string' ? code : undefined,
                    message: typeof message === 'string' ? message : res.statusText || 'Request failed',
                    statement_index: typeof statement_index === 'number' ? statement_index : undefined,
                    fields:
                        fields && typeof fields === 'object' ? (fields as Record<string, string[]>) : undefined,
                    details: Object.keys(details).length ? details : undefined,
                },
                res.status,
            );
        }
        if (typeof e === 'string') return fail({ message: e }, res.status);
    }
    if (body && typeof body === 'object' && 'message' in body) {
        return fail({ message: String((body as { message: unknown }).message) }, res.status);
    }
    const text = typeof body === 'string' && body.trim() ? body.trim().slice(0, 500) : '';
    return fail({ message: text || res.statusText || `Request failed with status ${res.status}` }, res.status);
}

/**
 * JSON.parse, but integers beyond 2^53 stay exact as strings of digits. Rounded,
 * such an id would point at another row.
 */
export function parseJson(text: string): unknown {
    if (!/\d{16}/.test(text)) return JSON.parse(text);
    const exact = (_key: string, value: unknown, context?: { source?: string }) =>
        typeof value === 'number' && !Number.isSafeInteger(value) && /^-?\d+$/.test(context?.source ?? '') ? context!.source : value;
    return JSON.parse(text, exact);
}

async function readBody(res: Response): Promise<unknown> {
    if (res.status === 204) return null;
    const type = res.headers.get('content-type') ?? '';
    const text = await res.text().catch(() => '');
    if (!text) return null;
    if (type.includes('json') || /^[[{]/.test(text.trim())) {
        try {
            return parseJson(text);
        } catch {
            return text;
        }
    }
    return text;
}

function networkError(err: unknown): Failure {
    const message = err instanceof Error ? err.message : String(err);
    return fail({ code: 'network_error', message: `Network error: ${message}` }, 0);
}

/** Not `instanceof Response`: Expo's fetch and polyfills answer with a class of their own. */
const isResponse = (res: Response | Failure): res is Response => 'ok' in res;

interface RequestInitish {
    method?: string;
    headers?: Record<string, string>;
    body?: BodyInit | null;
    signal?: AbortSignal;
}

/** How requests keep the signed-in user's token fresh. */
interface TokenHooks {
    /** Refreshes the session first when its access token is (about to be) expired. */
    prepare(): Promise<void>;
    /** After a 401: refreshes the session once and reports whether to retry with the new token. */
    unauthorized(usedAuthorization: string | undefined): Promise<boolean>;
}

class Http {
    constructor(
        readonly url: string,
        private readonly fetcher: typeof fetch,
        private readonly headers: () => Record<string, string>,
        private readonly tokens?: TokenHooks,
    ) {}

    async raw(path: string, init: RequestInitish = {}): Promise<Response | Failure> {
        await this.tokens?.prepare();
        const first = await this.send(path, init);
        if (!isResponse(first.res) || first.res.status !== 401 || !this.tokens || init.headers?.Authorization) {
            return first.res;
        }
        if (!(await this.tokens.unauthorized(first.authorization))) return first.res;
        return (await this.send(path, init)).res;
    }

    private async send(path: string, init: RequestInitish): Promise<{ res: Response | Failure; authorization?: string }> {
        // URL parsing collapses `.` and `..`, so a slug or file path like
        // `../../api/v1/...` would send this client's key to another route.
        if (path.split(/[?#]/)[0]!.split('/').some((s) => s === '.' || s === '..')) {
            return { res: fail({ code: 'invalid_path', message: `The path "${path}" has a "." or ".." segment` }, 400) };
        }
        const headers = { ...this.headers(), ...init.headers };
        try {
            const res = await this.fetcher(this.url + path, {
                method: init.method ?? 'GET',
                headers,
                body: init.body ?? null,
                signal: init.signal,
            });
            return { res, authorization: headers.Authorization };
        } catch (err) {
            return { res: networkError(err) };
        }
    }

    async json<T>(path: string, init: RequestInitish & { json?: unknown } = {}): Promise<Result<T>> {
        const headers: Record<string, string> = { Accept: 'application/json', ...init.headers };
        let body = init.body;
        if (init.json !== undefined) {
            headers['Content-Type'] = 'application/json';
            body = JSON.stringify(init.json);
        }
        const res = await this.raw(path, { ...init, headers, body });
        if (!isResponse(res)) return res;
        if (!res.ok) return errorFrom(res);
        return ok((await readBody(res)) as T, res.status);
    }
}

function encodePath(path: string): string {
    return path
        .split('/')
        .filter((p) => p !== '')
        .map(encodeURIComponent)
        .join('/');
}

// ---------------------------------------------------------------------------
// Query builder (REST)
// ---------------------------------------------------------------------------

export type FilterOperator = 'eq' | 'neq' | 'gt' | 'gte' | 'lt' | 'lte' | 'like' | 'ilike' | 'is' | 'in';
export type Metric = 'cosine' | 'l2' | 'dot';
type Method = 'GET' | 'POST' | 'PATCH' | 'DELETE';

function literal(value: unknown): string {
    if (value === null || value === undefined) return 'null';
    if (typeof value === 'boolean' || typeof value === 'number' || typeof value === 'bigint') return String(value);
    if (value instanceof Date) return value.toISOString();
    if (typeof value === 'object') return JSON.stringify(value);
    return String(value);
}

function listLiteral(values: readonly unknown[]): string {
    const items = values.map((v) => {
        const s = literal(v);
        return /[,()"\\\s]/.test(s) ? `"${s.replace(/\\/g, '\\\\').replace(/"/g, '\\"')}"` : s;
    });
    return `(${items.join(',')})`;
}

function filterValue(op: FilterOperator, value: unknown): string {
    if (op === 'in') return listLiteral(Array.isArray(value) ? value : [value]);
    return literal(value);
}

export interface RelatedOptions {
    /** The related table to apply this to, by its name in `select()`; `'comments.author'` when nested. */
    referencedTable?: string;
}

/**
 * A chainable, thenable request against one table. Add filters, ordering and
 * paging, then `await` it.
 */
export class QueryBuilder<T = Row[]> implements PromiseLike<Result<T>> {
    protected params = new URLSearchParams();
    protected orders: string[] = [];
    protected countExact = false;
    protected headOnly = false;
    protected cardinality: 'many' | 'single' | 'maybe' = 'many';
    protected signal?: AbortSignal;

    constructor(
        protected readonly http: Http,
        protected readonly path: string,
        protected method: Method,
        protected body?: unknown,
    ) {}

    /**
     * Choose the columns to return (comma separated, `*` for all). On writes, chooses the returned columns.
     *
     * Related tables go along through their foreign keys: `'id, title, comments(id, body), author:profiles(name)'`.
     * Filters reach them with a dot: `.eq('comments.approved', true)`.
     */
    select<R = Row>(columns = '*', options: { count?: 'exact'; head?: boolean } = {}): QueryBuilder<R[]> {
        const cleaned = columns.replace(/\s+/g, '');
        if (cleaned && cleaned !== '*') this.params.set('select', cleaned);
        else this.params.delete('select');
        if (options.count === 'exact') this.countExact = true;
        if (options.head) this.headOnly = true;
        return this as unknown as QueryBuilder<R[]>;
    }

    private filter(column: string, op: string, value: string): this {
        this.params.append(column, `${op}.${value}`);
        return this;
    }

    /** `column = value` */
    eq(column: string, value: unknown): this {
        return this.filter(column, 'eq', literal(value));
    }
    /** `column <> value` */
    neq(column: string, value: unknown): this {
        return this.filter(column, 'neq', literal(value));
    }
    /** `column > value` */
    gt(column: string, value: unknown): this {
        return this.filter(column, 'gt', literal(value));
    }
    /** `column >= value` */
    gte(column: string, value: unknown): this {
        return this.filter(column, 'gte', literal(value));
    }
    /** `column < value` */
    lt(column: string, value: unknown): this {
        return this.filter(column, 'lt', literal(value));
    }
    /** `column <= value` */
    lte(column: string, value: unknown): this {
        return this.filter(column, 'lte', literal(value));
    }
    /** Case-sensitive pattern match. Use `%` as the wildcard. */
    like(column: string, pattern: string): this {
        return this.filter(column, 'like', pattern);
    }
    /** Case-insensitive pattern match. Use `%` as the wildcard. */
    ilike(column: string, pattern: string): this {
        return this.filter(column, 'ilike', pattern);
    }
    /** `column IS NULL`, `IS TRUE` or `IS FALSE`. */
    is(column: string, value: null | boolean): this {
        return this.filter(column, 'is', literal(value));
    }
    /** `column IN (values...)` */
    in(column: string, values: readonly unknown[]): this {
        return this.filter(column, 'in', listLiteral(values));
    }
    /** Negates an operator: `.not('status', 'eq', 'draft')`, `.not('deleted_at', 'is', null)`. */
    not(column: string, operator: FilterOperator, value: unknown): this {
        return this.filter(column, `not.${operator}`, filterValue(operator, value));
    }
    /** Adds any filter by operator name: `.match('age', 'gte', 18)`. */
    match(column: string, operator: FilterOperator | `not.${FilterOperator}`, value: unknown): this {
        const op = operator.replace(/^not\./, '') as FilterOperator;
        return this.filter(column, operator, filterValue(op, value));
    }

    /** Sort by a column. Call again to add more sort keys. `referencedTable` sorts the related rows of a `select()`. */
    order(column: string, options: { ascending?: boolean } & RelatedOptions = {}): this {
        const key = options.ascending === false ? `${column}.desc` : column;
        if (options.referencedTable) {
            const name = `${options.referencedTable}.order`;
            const before = this.params.get(name);
            this.params.set(name, before ? `${before},${key}` : key);
        } else this.orders.push(key);
        return this;
    }

    /**
     * Return at most `count` rows (the server caps this at 1000, default 100).
     * `referencedTable` limits the related rows of each row instead.
     */
    limit(count: number, options: RelatedOptions = {}): this {
        const name = options.referencedTable ? `${options.referencedTable}.limit` : 'limit';
        this.params.set(name, String(Math.max(0, Math.floor(count))));
        return this;
    }

    /** Skip `count` rows. */
    offset(count: number): this {
        this.params.set('offset', String(Math.max(0, Math.floor(count))));
        return this;
    }

    /** Return rows `from` to `to`, both inclusive and 0-based. */
    range(from: number, to: number): this {
        this.offset(from);
        return this.limit(to - from + 1);
    }

    /** Resolve to one row; fails unless exactly one row matches. */
    single<R = T extends (infer U)[] ? U : T>(): QueryBuilder<R> {
        this.cardinality = 'single';
        return this as unknown as QueryBuilder<R>;
    }

    /** Resolve to one row or null; fails if more than one row matches. */
    maybeSingle<R = T extends (infer U)[] ? U : T>(): QueryBuilder<R | null> {
        this.cardinality = 'maybe';
        return this as unknown as QueryBuilder<R | null>;
    }

    /** Cancel the request with an AbortSignal. */
    abortSignal(signal: AbortSignal): this {
        this.signal = signal;
        return this;
    }

    /** The URL this builder will call (handy for debugging and docs). */
    toURL(): string {
        return this.http.url + this.path + this.query();
    }

    protected query(): string {
        const params = new URLSearchParams(this.params);
        if (this.orders.length) params.set('order', this.orders.join(','));
        if (this.countExact) params.set('count', 'exact');
        if (this.headOnly) params.set('limit', '1');
        if (this.cardinality !== 'many' && this.method === 'GET' && !params.has('limit')) params.set('limit', '2');
        const s = params.toString();
        return s ? `?${s}` : '';
    }

    // Thenable on purpose: `await tp.from('t').select()` runs the request.
    // oxlint-disable-next-line unicorn/no-thenable
    then<A = Result<T>, B = never>(
        onfulfilled?: ((value: Result<T>) => A | PromiseLike<A>) | null,
        onrejected?: ((reason: unknown) => B | PromiseLike<B>) | null,
    ): PromiseLike<A | B> {
        return this.execute().then(onfulfilled, onrejected);
    }

    protected async execute(): Promise<Result<T>> {
        const headers: Record<string, string> = { Accept: 'application/json' };
        let body: string | undefined;
        let query = this.query();
        if (this.body !== undefined) {
            headers['Content-Type'] = 'application/json';
            let payload = this.body;
            if (this.path.endsWith('/nearest') && this.params.has('select')) {
                // Vector search reads `select` from the JSON body, not the query string.
                payload = { ...(this.body as object), select: this.params.get('select') };
                const params = new URLSearchParams(query.slice(1));
                params.delete('select');
                const rest = params.toString();
                query = rest ? `?${rest}` : '';
            }
            body = JSON.stringify(payload);
        }
        if (this.countExact) headers['Prefer'] = 'count=exact';

        const res = await this.http.raw(this.path + query, {
            method: this.method,
            headers,
            body,
            signal: this.signal,
        });
        if (!isResponse(res)) return res;
        if (!res.ok) return errorFrom(res);

        const total = res.headers.get('x-total-count');
        const count = total !== null && total !== '' ? Number(total) : null;
        const payload = await readBody(res);
        const rows: unknown[] = Array.isArray(payload) ? payload : payload == null ? [] : [payload];

        if (this.headOnly) return ok(null as T, res.status, count);
        if (this.cardinality === 'many') return ok(rows as T, res.status, count);
        if (rows.length > 1) {
            return fail({ code: 'multiple_rows', message: `Expected one row, got ${rows.length}` }, 406);
        }
        if (rows.length === 0) {
            if (this.cardinality === 'maybe') return ok(null as T, res.status, count);
            return fail({ code: 'not_found', message: 'Expected one row, got none' }, 406);
        }
        return ok(rows[0] as T, res.status, count);
    }
}

export interface NearestOptions {
    /** How many neighbours to return. Default 10. */
    k?: number;
    /** The distance function. Default `cosine`. */
    metric?: Metric;
}

/** Entry point for one table: `tp.from('todos')`. */
export class TableClient<R extends object = Row> {
    constructor(
        private readonly http: Http,
        private readonly path: string,
    ) {}

    /** Read rows. */
    select<T extends object = R>(columns = '*', options: { count?: 'exact'; head?: boolean } = {}): QueryBuilder<T[]> {
        return new QueryBuilder<T[]>(this.http, this.path, 'GET').select<T>(columns, options);
    }

    /** Insert one row or many. Resolves to the inserted rows. */
    insert<T extends object = R>(values: Partial<T> | Partial<T>[]): QueryBuilder<T[]> {
        return new QueryBuilder<T[]>(this.http, this.path, 'POST', values);
    }

    /** Update the rows matched by the filters you chain. Resolves to the updated rows. */
    update<T extends object = R>(values: Partial<T>): QueryBuilder<T[]> {
        return new QueryBuilder<T[]>(this.http, this.path, 'PATCH', values);
    }

    /** Delete the rows matched by the filters you chain. Resolves to the deleted rows. */
    delete<T extends object = R>(): QueryBuilder<T[]> {
        return new QueryBuilder<T[]>(this.http, this.path, 'DELETE');
    }

    /**
     * Vector similarity search on an `F32_BLOB(n)` column. Resolves to the
     * nearest rows, closest first, each with a `_distance` field. Chain
     * filters and `.select()` to narrow the candidates.
     */
    nearest<T extends object = R>(
        column: string,
        vector: readonly number[] | Float32Array,
        options: NearestOptions = {},
    ): QueryBuilder<(T & { _distance: number })[]> {
        return new QueryBuilder<(T & { _distance: number })[]>(this.http, this.path + '/nearest', 'POST', {
            column,
            vector: Array.from(vector),
            k: options.k ?? 10,
            metric: options.metric ?? 'cosine',
        });
    }
}

// ---------------------------------------------------------------------------
// SQL
// ---------------------------------------------------------------------------

/** The outcome of one SQL statement. */
export interface SqlResult {
    statement: string;
    columns: string[];
    rows: unknown[][];
    rows_affected: number;
    last_insert_id: number;
    duration_ms: number;
}

// ---------------------------------------------------------------------------
// Auth
// ---------------------------------------------------------------------------

/** An OAuth provider account connected to a user. */
export interface UserIdentity {
    provider: string;
    /** The email the provider reported. */
    email: string;
    created_at: string;
    last_sign_in_at: string | null;
}

/**
 * The signed-in user: the auth fields below plus every column of their row in
 * the project's `users` table that clients may read (`name`, `avatar_url` and
 * whatever columns you add). Pass a type for your columns to get them typed:
 * `(await tp.auth.getUser()).data.user as User<{ username: string | null }>`.
 */
export type User<Profile extends object = Record<string, unknown>> = Profile & {
    id: string;
    email: string;
    created_at?: string;
    last_sign_in_at?: string | null;
    /** When a provider the project trusts confirmed the email; null otherwise. */
    email_confirmed_at?: string | null;
    /** False for users who only sign in with OAuth: they can set a password without `currentPassword`. */
    has_password?: boolean;
    /** Connected OAuth providers. */
    identities?: UserIdentity[];
    /** Legacy free-form data, used only when the project has no `users` table of its own. */
    data?: Record<string, unknown>;
    [key: string]: unknown;
};

/** OAuth options shared by `signInWithOAuth` and `linkIdentity`. */
export interface OAuthOptions {
    /** Where the user comes back with `?code=`; must be on the project's redirect allowlist. */
    redirectTo?: string;
    /** Extra scopes, space separated. */
    scopes?: string;
    /** Return the provider URL without navigating to it. */
    skipBrowserRedirect?: boolean;
}

export interface Session {
    access_token: string;
    /** Exchanged for the next access token; each refresh returns a new one. */
    refresh_token?: string;
    token_type: string;
    expires_in: number;
    /** Unix time in seconds when `access_token` expires. */
    expires_at: number;
    user: User;
}

export type AuthEvent = 'INITIAL_SESSION' | 'SIGNED_IN' | 'SIGNED_OUT' | 'USER_UPDATED' | 'TOKEN_REFRESHED' | 'TOKEN_EXPIRED';
export type AuthListener = (event: AuthEvent, session: Session | null) => void;

interface TokenResponse {
    access_token: string;
    refresh_token?: string;
    token_type?: string;
    expires_in?: number;
    user: User;
}

/** Refresh this long before the access token expires, in seconds. */
const REFRESH_MARGIN = 60;

function browserStorage(): StorageLike | undefined {
    try {
        const ls = (globalThis as { localStorage?: StorageLike }).localStorage;
        if (!ls) return undefined;
        const probe = '__tidepool_probe__';
        ls.setItem(probe, '1');
        ls.removeItem(probe);
        return ls;
    } catch {
        return undefined;
    }
}

type LockManagerish = { request<T>(name: string, callback: () => Promise<T>): Promise<T> };

/** Runs fn while holding a lock shared by every tab of this origin, when the browser has Web Locks. */
async function withTabLock<T>(name: string, fn: () => Promise<T>): Promise<T> {
    const locks = (globalThis as { navigator?: { locks?: LockManagerish } }).navigator?.locks;
    if (!locks || typeof locks.request !== 'function') return fn();
    return locks.request(name, fn);
}

function base64url(bytes: Uint8Array): string {
    let bin = '';
    for (const b of bytes) bin += String.fromCharCode(b);
    return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

function randomVerifier(): string {
    return base64url(crypto.getRandomValues(new Uint8Array(32)));
}

async function pkceChallenge(verifier: string): Promise<string> {
    return base64url(new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(verifier))));
}

function now(): number {
    return Math.floor(Date.now() / 1000);
}

function unrefTimer(t: ReturnType<typeof setTimeout>): void {
    // Don't keep Node processes alive for a refresh an hour away.
    (t as { unref?: () => void }).unref?.();
}

/**
 * Signs end users in and keeps them signed in. A session holds a short-lived
 * access token and a refresh token; the client refreshes shortly before the
 * access token expires, when it loads an expired one, and once after a 401.
 * Tabs share the session through storage and take turns refreshing (Web
 * Locks), so one refresh serves them all.
 */
export class AuthClient {
    private session: Session | null = null;
    private listeners = new Set<AuthListener>();
    private readonly storage?: StorageLike;
    private readonly storageKey: string;
    private readonly shared: boolean;
    private refreshing: Promise<Result<{ user: User; session: Session }>> | null = null;
    private readonly exchanges = new Map<string, Promise<Result<{ user: User; session: Session }>>>();
    private timer: ReturnType<typeof setTimeout> | null = null;
    private failures = 0;
    private retryAt = 0;
    private epoch = 0;
    private initial: Promise<unknown> = Promise.resolve();

    constructor(
        private readonly http: Http,
        private readonly keyHttp: Http,
        ref: string,
        options: ClientOptions['auth'] = {},
        private readonly onToken: (token: string | null, event: AuthEvent) => void,
    ) {
        this.storageKey = options.storageKey ?? `tidepool.auth.${ref}`;
        const persist = options.persistSession ?? true;
        this.storage = persist ? (options.storage ?? browserStorage()) : undefined;
        this.shared = !!this.storage && !options.storage;
        this.session = this.load();
        if (this.session) {
            if (this.stale()) this.initial = this.refreshSession();
            else this.schedule();
        }

        const w = globalThis as {
            addEventListener?: (type: string, cb: (e: { key: string | null }) => void) => void;
            document?: { visibilityState?: string; addEventListener?: (type: string, cb: () => void) => void };
        };
        if (this.shared && typeof w.addEventListener === 'function') {
            w.addEventListener('storage', (e) => {
                if (e.key !== this.storageKey) return;
                this.adopt(this.load());
            });
        }
        // Timers stall while a laptop sleeps; catch up when the tab is seen again.
        w.document?.addEventListener?.('visibilitychange', () => {
            if (w.document?.visibilityState === 'visible' && this.stale()) void this.refreshSession();
        });
    }

    /** The current access token, if a user is signed in and it has not expired. */
    get accessToken(): string | null {
        const s = this.current();
        return s && s.expires_at > now() ? s.access_token : null;
    }

    /**
     * Create a user with email and password. `options.data` fills columns of
     * their row in the `users` table (`name`, `avatar_url` and the columns you
     * added); keys that aren't columns, or that end users may not set
     * (read-only columns such as `role`), fail with a 400 and nothing is
     * created. Signs the user in when the server returns a session.
     */
    async signUp(credentials: {
        email: string;
        password: string;
        options?: { data?: Record<string, unknown> };
    }): Promise<Result<{ user: User; session: Session | null }>> {
        const res = await this.keyHttp.json<TokenResponse | User | { user: User }>('/signup', {
            method: 'POST',
            json: { email: credentials.email, password: credentials.password, data: credentials.options?.data },
        });
        if (res.error) return res;
        const body = res.data as Partial<TokenResponse> & Partial<User> & { user?: User };
        if (body.access_token && body.user) {
            const session = this.store(body as TokenResponse, 'SIGNED_IN');
            return ok({ user: session.user, session }, res.status);
        }
        const user = (body.user ?? body) as User;
        return ok({ user, session: null }, res.status);
    }

    /** Sign in with email and password. The session is kept, used for every later request and refreshed as needed. */
    async signInWithPassword(credentials: {
        email: string;
        password: string;
    }): Promise<Result<{ user: User; session: Session }>> {
        const res = await this.keyHttp.json<TokenResponse>('/token', {
            method: 'POST',
            json: { email: credentials.email, password: credentials.password },
        });
        if (res.error) return res;
        const session = this.store(res.data, 'SIGNED_IN');
        return ok({ user: session.user, session }, res.status);
    }

    /**
     * Start signing in with an OAuth provider enabled on the project ("github",
     * "google", "discord" or a custom connection's slug). In a browser this
     * navigates away; the user comes back to `redirectTo` with `?code=`, which
     * `exchangeCodeForSession` turns into a session. `redirectTo` must be on
     * the project's redirect allowlist.
     */
    async signInWithOAuth(credentials: {
        provider: string;
        options?: OAuthOptions;
    }): Promise<Result<{ provider: string; url: string }>> {
        const challenge = await this.startPkce('signInWithOAuth');
        if ('error' in challenge) return challenge;
        const query = new URLSearchParams({
            provider: credentials.provider,
            code_challenge: challenge.value,
            code_challenge_method: 'S256',
        });
        const { redirectTo, scopes, skipBrowserRedirect } = credentials.options ?? {};
        if (redirectTo) query.set('redirect_to', redirectTo);
        if (scopes) query.set('scopes', scopes);
        return this.go(credentials.provider, `${this.keyHttp.url}/authorize?${query}`, skipBrowserRedirect);
    }

    /**
     * Connect another OAuth provider to the signed-in user, so they can sign
     * in with it too. Works like `signInWithOAuth`: the user comes back to
     * `redirectTo` with `?code=`, and `exchangeCodeForSession` gives a session
     * for the same user. Fails with `identity_already_linked` (in the redirect
     * URL) when that provider account belongs to another user.
     */
    async linkIdentity(
        credentials: { provider: string } & OAuthOptions & { options?: OAuthOptions },
    ): Promise<Result<{ provider: string; url: string }>> {
        await this.prepare();
        if (!this.current()) return fail({ code: 'no_session', message: 'No user is signed in' }, 401);
        const challenge = await this.startPkce('linkIdentity');
        if ('error' in challenge) return challenge;
        const opts = { ...credentials, ...credentials.options };
        const res = await this.http.json<{ url: string }>('/user/identities', {
            method: 'POST',
            json: {
                provider: credentials.provider,
                redirect_to: opts.redirectTo,
                scopes: opts.scopes,
                code_challenge: challenge.value,
                code_challenge_method: 'S256',
            },
        });
        if (res.error) return res;
        return this.go(credentials.provider, res.data.url, opts.skipBrowserRedirect);
    }

    /**
     * Disconnect an OAuth provider from the signed-in user. Refused when it is
     * their only way to sign in (no password and no other provider).
     */
    async unlinkIdentity(provider: string | { provider: string }): Promise<Result<{ user: User }>> {
        await this.prepare();
        if (!this.current()) return fail({ code: 'no_session', message: 'No user is signed in' }, 401);
        const name = typeof provider === 'string' ? provider : provider.provider;
        const res = await this.http.json<User>(`/user/identities/${encodeURIComponent(name)}`, { method: 'DELETE' });
        if (res.error) return res;
        this.updateStoredUser(res.data);
        return ok({ user: res.data }, res.status);
    }

    private async startPkce(caller: string): Promise<{ value: string } | Failure> {
        if (!this.storage) {
            return fail(
                {
                    code: 'no_storage',
                    message: `${caller} needs storage to keep the PKCE verifier until the user comes back`,
                },
                0,
            );
        }
        const verifier = randomVerifier();
        this.storage.setItem(this.verifierKey, verifier);
        return { value: await pkceChallenge(verifier) };
    }

    private go(
        provider: string,
        url: string,
        skipBrowserRedirect?: boolean,
    ): Success<{ provider: string; url: string }> {
        const w = globalThis as { location?: { assign(url: string): void } };
        if (!skipBrowserRedirect && w.location) w.location.assign(url);
        return ok({ provider, url }, 200);
    }

    private updateStoredUser(user: User): void {
        if (!this.session) return;
        this.session = { ...this.session, user };
        this.save();
        this.emit('USER_UPDATED');
    }

    /**
     * Finish an OAuth sign-in: trade the one-time `code` from the redirect URL
     * for a session. The code works once, within five minutes, and only with
     * the verifier `signInWithOAuth` stored in this browser.
     */
    exchangeCodeForSession(code: string): Promise<Result<{ user: User; session: Session }>> {
        // A callback that runs twice (React StrictMode) shares one exchange:
        // the server accepts each code once.
        let exchange = this.exchanges.get(code);
        if (!exchange) {
            exchange = this.exchange(code).finally(() => this.exchanges.delete(code));
            this.exchanges.set(code, exchange);
        }
        return exchange;
    }

    private async exchange(code: string): Promise<Result<{ user: User; session: Session }>> {
        const verifier = this.storage?.getItem(this.verifierKey);
        if (!verifier) return fail({ code: 'no_verifier', message: 'No OAuth sign-in was started in this browser' }, 400);
        const res = await this.keyHttp.json<TokenResponse>('/token?grant_type=pkce', {
            method: 'POST',
            json: { auth_code: code, code_verifier: verifier },
        });
        this.storage?.removeItem(this.verifierKey);
        if (res.error) return res;
        const session = this.store(res.data, 'SIGNED_IN');
        return ok({ user: session.user, session }, res.status);
    }

    private get verifierKey(): string {
        return `${this.storageKey}-code-verifier`;
    }

    /**
     * Fetch the signed-in user from the server (validates the access token).
     * The user carries their `users` row: `user.name`, `user.avatar_url` and
     * your own columns (hidden columns excepted), and their `identities`.
     */
    async getUser(jwt?: string): Promise<Result<{ user: User }>> {
        if (!jwt) await this.prepare();
        const token = jwt ?? this.accessToken;
        if (!token) return fail({ code: 'no_session', message: 'No user is signed in' }, 401);
        const res = await this.http.json<User | { user: User }>('/user', jwt ? { headers: { Authorization: `Bearer ${jwt}` } } : {});
        if (res.error) return res;
        // The server answers with the user itself, whose users row may have a column named `user`.
        const user = (res.data && !('id' in res.data) && 'user' in res.data ? res.data.user : res.data) as User;
        if (!jwt) this.updateStoredUser(user);
        return ok({ user }, res.status);
    }

    /**
     * Update the signed-in user.
     *
     * `data` updates their row in the `users` table, with the same checks as
     * a REST update: unknown columns, read-only columns (such as `role`) and
     * the fields Tidepool Auth keeps in sync fail with a 400, and rules and
     * hooks apply.
     *
     * `password` changes the password; `currentPassword` is required unless
     * the user has none yet (signed up with OAuth). The server then ends all
     * of the user's sessions, so other devices are signed out, and this one
     * gets a new session.
     */
    async updateUser(attributes: {
        data: Record<string, unknown>;
    }): Promise<Result<{ user: User; session: Session | null }>>;
    async updateUser(attributes: {
        password: string;
        currentPassword?: string;
        data?: Record<string, unknown>;
    }): Promise<Result<{ user: User; session: Session }>>;
    async updateUser(attributes: {
        password?: string;
        currentPassword?: string;
        data?: Record<string, unknown>;
    }): Promise<Result<{ user: User; session: Session | null }>> {
        await this.prepare();
        if (!this.current()) return fail({ code: 'no_session', message: 'No user is signed in' }, 401);
        const res = await this.http.json<TokenResponse | User>('/user', {
            method: 'PUT',
            json: {
                data: attributes.data,
                password: attributes.password,
                current_password: attributes.currentPassword,
            },
        });
        if (res.error) return res;
        if ('access_token' in res.data) {
            const session = this.store(res.data as TokenResponse, 'USER_UPDATED');
            return ok({ user: session.user, session }, res.status);
        }
        const user = res.data as User;
        this.updateStoredUser(user);
        return ok({ user, session: this.current() }, res.status);
    }

    /**
     * The current session from memory or storage. An expired access token is
     * refreshed first; the session is null when that fails for good.
     */
    async getSession(): Promise<Success<{ session: Session | null }>> {
        await this.prepare();
        return ok({ session: this.current() }, 200);
    }

    /** Use tokens you obtained elsewhere (for example, from a server). */
    async setSession(accessToken: string, refreshToken?: string): Promise<Result<{ user: User; session: Session }>> {
        const exp = decodeExp(accessToken);
        if (refreshToken && exp !== null && exp - now() <= REFRESH_MARGIN) {
            this.session = { access_token: accessToken, refresh_token: refreshToken, token_type: 'bearer', expires_in: 0, expires_at: exp, user: { id: '', email: '' } };
            return this.refreshSession('SIGNED_IN');
        }
        const res = await this.getUser(accessToken);
        if (res.error) return res;
        const session = this.store(
            {
                access_token: accessToken,
                refresh_token: refreshToken,
                token_type: 'bearer',
                expires_in: exp ? exp - now() : 3600,
                user: res.data.user,
            },
            'SIGNED_IN',
        );
        return ok({ user: session.user, session }, res.status);
    }

    /**
     * Get a new access token (and refresh token) now. The client does this by
     * itself; call it to pick up changes made on the server. Fails, and signs
     * the user out, when the session has ended (signed out elsewhere, revoked,
     * or unused for 30 days).
     */
    refreshSession(event: AuthEvent = 'TOKEN_REFRESHED'): Promise<Result<{ user: User; session: Session }>> {
        this.refreshing ??= this.refresh(event).finally(() => {
            this.refreshing = null;
        });
        return this.refreshing;
    }

    /**
     * Sign out: ends the session on the server and forgets it here. With
     * `scope: 'global'` every device of the user is signed out; with
     * `'others'` every device but this one.
     */
    async signOut(options: { scope?: 'local' | 'global' | 'others' } = {}): Promise<Result<null>> {
        const scope = options.scope ?? 'local';
        const s = this.session;
        let result: Result<null> = ok(null, 200);
        if (s) {
            const q = scope === 'local' ? '' : `?scope=${scope}`;
            const res = s.refresh_token
                ? await this.keyHttp.json<null>(`/logout${q}`, { method: 'POST', json: { refresh_token: s.refresh_token } })
                : s.expires_at > now()
                  ? await this.keyHttp.json<null>(`/logout${q}`, { method: 'POST', headers: { Authorization: `Bearer ${s.access_token}` } })
                  : ok(null, 204);
            // A session the server no longer knows is signed out all the same.
            if (res.error && res.status !== 400 && res.status !== 401) result = res;
        }
        if (scope !== 'others') this.clear('SIGNED_OUT');
        return result;
    }

    /** Listen for auth events. The callback fires once right away with `INITIAL_SESSION`. */
    onAuthStateChange(callback: AuthListener): { data: { subscription: { unsubscribe: () => void } } } {
        this.listeners.add(callback);
        void this.initial.then(() => {
            if (this.listeners.has(callback)) callback('INITIAL_SESSION', this.current());
        });
        return { data: { subscription: { unsubscribe: () => this.listeners.delete(callback) } } };
    }

    /** @internal Refreshes before a request when the access token is (about to be) expired. */
    async prepare(): Promise<void> {
        await this.pendingRefresh();
    }

    /**
     * @internal The refresh in flight, or a new one when the session is stale;
     * null when there is nothing to wait for (including while backing off
     * after a failed attempt).
     */
    pendingRefresh(): Promise<unknown> | null {
        if (this.refreshing) return this.refreshing;
        if (!this.stale() || Date.now() < this.retryAt) return null;
        return this.refreshSession();
    }

    /** @internal After a 401 with the user's token: refresh once and say whether to retry. */
    async unauthorized(used: string | undefined): Promise<boolean> {
        const s = this.session;
        if (!s?.refresh_token || !used) return false;
        if (used !== `Bearer ${s.access_token}`) return true; // refreshed meanwhile
        const res = await this.refreshSession();
        return !res.error;
    }

    /** @internal Whether the session needs a refresh before it is used. */
    stale(): boolean {
        const s = this.session;
        return !!s?.refresh_token && s.expires_at - now() <= REFRESH_MARGIN;
    }

    private current(): Session | null {
        const s = this.session;
        if (s && !s.refresh_token && s.expires_at <= now()) this.clear('TOKEN_EXPIRED');
        return this.session;
    }

    private async refresh(event: AuthEvent): Promise<Result<{ user: User; session: Session }>> {
        const epoch = this.epoch;
        const used = this.session?.refresh_token;
        if (!used) return fail({ code: 'no_session', message: 'No session to refresh' }, 401);

        return withTabLock(`tidepool.auth.refresh:${this.storageKey}`, async () => {
            // Another tab may have refreshed while this one waited for the lock.
            if (this.shared) {
                const stored = this.load();
                if (stored?.refresh_token && stored.refresh_token !== used && stored.expires_at - now() > REFRESH_MARGIN) {
                    this.adopt(stored);
                    return ok({ user: stored.user, session: stored }, 200);
                }
            }
            const res = await this.keyHttp.json<TokenResponse>('/token?grant_type=refresh_token', {
                method: 'POST',
                json: { refresh_token: used },
                signal: typeof AbortSignal.timeout === 'function' ? AbortSignal.timeout(15_000) : undefined,
            });
            if (epoch !== this.epoch) {
                return fail({ code: 'session_changed', message: 'The session changed while it was being refreshed' }, 409);
            }
            if (res.error) {
                if (res.status === 400 || res.status === 401) {
                    this.clear('TOKEN_EXPIRED');
                } else {
                    // Offline or a server hiccup: keep the session and try again soon.
                    this.retryLater();
                }
                return res;
            }
            this.failures = 0;
            this.retryAt = 0;
            const session = this.store(res.data, event);
            return ok({ user: session.user, session }, res.status);
        });
    }

    private store(t: TokenResponse, event: AuthEvent): Session {
        const expiresIn = t.expires_in ?? decodeExpiresIn(t.access_token) ?? 3600;
        // A new session (not a refresh of this one) outdates refreshes in flight.
        if (event !== 'TOKEN_REFRESHED') this.epoch++;
        this.session = {
            access_token: t.access_token,
            refresh_token: t.refresh_token,
            token_type: t.token_type ?? 'bearer',
            expires_in: expiresIn,
            expires_at: now() + expiresIn,
            user: t.user,
        };
        this.save();
        this.schedule();
        this.onToken(this.session.access_token, event);
        this.emit(event);
        return this.session;
    }

    /** Takes over a session another tab stored (or removed). */
    private adopt(next: Session | null): void {
        const prev = this.session;
        if (next?.access_token === prev?.access_token) return;
        this.epoch++;
        this.session = next;
        this.schedule();
        if (!next) {
            this.onToken(null, 'SIGNED_OUT');
            this.emit('SIGNED_OUT');
            return;
        }
        const event: AuthEvent = prev && prev.user.id === next.user.id ? 'TOKEN_REFRESHED' : 'SIGNED_IN';
        this.onToken(next.access_token, event);
        this.emit(event);
    }

    private clear(reason: 'SIGNED_OUT' | 'TOKEN_EXPIRED'): void {
        const had = this.session !== null;
        this.epoch++;
        this.session = null;
        this.schedule();
        this.storage?.removeItem(this.storageKey);
        this.onToken(null, 'SIGNED_OUT');
        if (!had) return;
        if (reason === 'TOKEN_EXPIRED') this.emit('TOKEN_EXPIRED');
        this.emit('SIGNED_OUT');
    }

    /** Sets the timer for the next refresh. */
    private schedule(delaySeconds?: number): void {
        if (this.timer) clearTimeout(this.timer);
        this.timer = null;
        const s = this.session;
        if (!s?.refresh_token) return;
        const wait = delaySeconds ?? Math.max(0, s.expires_at - REFRESH_MARGIN - now());
        this.timer = setTimeout(() => {
            this.timer = null;
            void this.refreshSession();
        }, wait * 1000);
        unrefTimer(this.timer);
    }

    private retryLater(): void {
        this.failures++;
        const delay = Math.min(60, 2 ** this.failures);
        this.retryAt = Date.now() + delay * 1000;
        this.schedule(delay);
    }

    private save(): void {
        if (this.session) this.storage?.setItem(this.storageKey, JSON.stringify(this.session));
    }

    private load(): Session | null {
        try {
            const raw = this.storage?.getItem(this.storageKey);
            if (!raw) return null;
            const s = JSON.parse(raw) as Session;
            if (!s || typeof s.access_token !== 'string') return null;
            return s.refresh_token || s.expires_at > now() ? s : null;
        } catch {
            return null;
        }
    }

    private emit(event: AuthEvent): void {
        // Copy first: a listener may unsubscribe while we iterate.
        // oxlint-disable-next-line unicorn/no-useless-spread
        for (const l of [...this.listeners]) {
            try {
                l(event, this.session);
            } catch (err) {
                console.error('[tidepool] auth listener failed', err);
            }
        }
    }
}

function decodeExp(jwt: string): number | null {
    try {
        const part = jwt.split('.')[1];
        if (!part) return null;
        const json = atob(part.replace(/-/g, '+').replace(/_/g, '/'));
        const exp = (JSON.parse(json) as { exp?: unknown }).exp;
        return typeof exp === 'number' ? exp : null;
    } catch {
        return null;
    }
}

function decodeExpiresIn(jwt: string): number | null {
    const exp = decodeExp(jwt);
    return exp ? exp - now() : null;
}

// ---------------------------------------------------------------------------
// Storage
// ---------------------------------------------------------------------------

export interface TransformOptions {
    width?: number;
    height?: number;
    format?: 'webp' | 'jpeg' | 'png';
    /** 1-100 */
    quality?: number;
    fit?: 'cover' | 'contain' | 'fill';
}

/**
 * Who may download a bucket's files: anyone with the URL (`public`), any
 * signed-in user, only the user whose id starts the path (`owner`:
 * `${user.id}/...`), or only the service role.
 */
export type BucketReadAccess = 'public' | 'authenticated' | 'owner' | 'service';

/** Who may upload, overwrite and delete files; `owner` means only under `${user.id}/`. */
export type BucketWriteAccess = 'owner' | 'authenticated' | 'service';

/** For each limit, `null` restores the default and `0` removes the limit. */
export interface BucketLimits {
    /** Largest accepted upload in bytes (default 50 MB). */
    file_size_limit?: number | null;
    /** Uploads per signed-in user per minute (default 60). Deletes are limited alike. */
    user_uploads_per_minute?: number | null;
    /** Uploads per minute by all users together (default 1000). */
    bucket_uploads_per_minute?: number | null;
    /** Files each user may keep in the bucket (default 1000). */
    max_objects_per_user?: number | null;
    /** Bytes each user may keep in the bucket (default no limit). */
    max_bytes_per_user?: number | null;
}

export interface BucketOptions extends BucketLimits {
    /** Shorthand for `read_access: 'public'`. */
    public?: boolean;
    /** Default `owner`. */
    read_access?: BucketReadAccess;
    /** Default `owner`. */
    write_access?: BucketWriteAccess;
    /** Accepted MIME types such as `image/png` or `image/*`. */
    allowed_mime_types?: string[] | null;
}

export interface Bucket extends BucketLimits {
    name: string;
    public: boolean;
    read_access?: BucketReadAccess;
    write_access?: BucketWriteAccess;
    allowed_mime_types?: string[] | null;
    created_at?: string;
    [key: string]: unknown;
}

export interface StorageObject {
    /** The object's path inside the bucket. */
    name: string;
    bucket?: string;
    path?: string;
    size?: number;
    content_type?: string;
    etag?: string;
    updated_at?: string;
    [key: string]: unknown;
}

export type UploadBody = Blob | ArrayBuffer | ArrayBufferView | string;

function transformQuery(t?: TransformOptions): string {
    if (!t) return '';
    const p = new URLSearchParams();
    for (const key of ['width', 'height', 'format', 'quality', 'fit'] as const) {
        const v = t[key];
        if (v !== undefined && v !== null) p.set(key, String(v));
    }
    const s = p.toString();
    return s ? `?${s}` : '';
}

export class BucketClient {
    constructor(
        private readonly storage: Http,
        private readonly api: Http,
        readonly bucket: string,
    ) {}

    private objectPath(path: string): string {
        return `/object/${encodeURIComponent(this.bucket)}/${encodePath(path)}`;
    }

    /**
     * Upload a file. A file already stored at `path` is replaced. The content
     * type comes from `contentType`, the Blob's type, or is sniffed by the
     * server. `upsert` is accepted for supabase-js compatibility; Tidepool
     * always replaces.
     */
    async upload(
        path: string,
        body: UploadBody,
        options: { contentType?: string; upsert?: boolean } = {},
    ): Promise<Result<{ path: string } & Record<string, unknown>>> {
        const headers: Record<string, string> = { Accept: 'application/json' };
        const type =
            options.contentType ?? (typeof Blob !== 'undefined' && body instanceof Blob && body.type ? body.type : '');
        headers['Content-Type'] = type || (typeof body === 'string' ? 'text/plain;charset=UTF-8' : 'application/octet-stream');

        const res = await this.storage.raw(this.objectPath(path), {
            method: 'PUT',
            headers,
            body: body as BodyInit,
        });
        if (!isResponse(res)) return res;
        if (!res.ok) return errorFrom(res);
        const json = (await readBody(res)) as Record<string, unknown> | null;
        return ok({ path, ...(json && typeof json === 'object' ? json : {}) }, res.status);
    }

    /** Download a file as a Blob. Pass `transform` to download a resized image. */
    async download(path: string, options: { transform?: TransformOptions } = {}): Promise<Result<Blob>> {
        const url = options.transform
            ? `/render/${encodeURIComponent(this.bucket)}/${encodePath(path)}${transformQuery(options.transform)}`
            : this.objectPath(path);
        const res = await this.storage.raw(url);
        if (!isResponse(res)) return res;
        if (!res.ok) return errorFrom(res);
        return ok(await res.blob(), res.status);
    }

    /** Delete files. Resolves to the paths that were removed. */
    async remove(paths: string[]): Promise<Result<string[]>> {
        const removed: string[] = [];
        for (const path of paths) {
            const res = await this.storage.raw(this.objectPath(path), { method: 'DELETE' });
            if (!isResponse(res)) return res;
            if (!res.ok && res.status !== 404) return errorFrom(res);
            removed.push(path);
        }
        return ok(removed, 200);
    }

    /**
     * List objects under a prefix, at most 1000 at a time; page with `limit`
     * and `offset`. Uses the management API: a service key lists any bucket,
     * the anon key only public ones.
     */
    async list(prefix = '', options: { limit?: number; offset?: number } = {}): Promise<Result<StorageObject[]>> {
        const params = new URLSearchParams();
        if (prefix) params.set('prefix', prefix);
        if (options.limit !== undefined) params.set('limit', String(options.limit));
        if (options.offset !== undefined) params.set('offset', String(options.offset));
        const q = String(params) && `?${params}`;
        const res = await this.api.json<StorageObject[] | { objects: StorageObject[] }>(
            `/buckets/${encodeURIComponent(this.bucket)}/objects${q}`,
        );
        if (res.error) return res;
        const list = Array.isArray(res.data) ? res.data : (res.data?.objects ?? []);
        return ok(list, res.status);
    }

    /**
     * The public URL of an object in a public bucket. With `transform`, the
     * URL points at the image renderer.
     */
    getPublicUrl(path: string, options: { transform?: TransformOptions; download?: boolean } = {}): {
        data: { publicUrl: string };
    } {
        const base = this.storage.url;
        let url = options.transform
            ? `${base}/render/${encodeURIComponent(this.bucket)}/${encodePath(path)}${transformQuery(options.transform)}`
            : `${base}${this.objectPath(path)}`;
        if (options.download) url += (url.includes('?') ? '&' : '?') + 'download=1';
        return { data: { publicUrl: url } };
    }
}

export class StorageClient {
    constructor(
        private readonly http: Http,
        private readonly api: Http,
    ) {}

    /** Work with the objects in one bucket. */
    from(bucket: string): BucketClient {
        return new BucketClient(this.http, this.api, bucket);
    }

    /** List buckets (service key). */
    async listBuckets(): Promise<Result<Bucket[]>> {
        return this.api.json<Bucket[]>('/buckets');
    }

    /**
     * Create a bucket (service key). By default signed-in users read and
     * write only their own folder, `${user.id}/...`; set `read_access` and
     * `write_access` (or `public: true`) to open it up. Optionally cap the
     * file size (bytes), allowed MIME types (`image/*` style wildcards work)
     * and per-user limits.
     */
    async createBucket(name: string, options: BucketOptions = {}): Promise<Result<Bucket>> {
        return this.api.json<Bucket>('/buckets', {
            method: 'POST',
            json: { name, ...options, public: !!options.public },
        });
    }

    /** Change a bucket's access rules or limits (service key). */
    async updateBucket(name: string, options: BucketOptions): Promise<Result<Bucket>> {
        return this.api.json<Bucket>(`/buckets/${encodeURIComponent(name)}`, { method: 'PATCH', json: options });
    }

    /** Delete a bucket and its objects (service key). */
    async deleteBucket(name: string): Promise<Result<null>> {
        return this.api.json<null>(`/buckets/${encodeURIComponent(name)}`, { method: 'DELETE' });
    }
}

// ---------------------------------------------------------------------------
// Functions
// ---------------------------------------------------------------------------

export interface InvokeOptions {
    /** A JSON-serializable value, string, Blob, FormData or ArrayBuffer. Objects are sent as JSON. */
    body?: unknown;
    /** HTTP method. Default `POST`. */
    method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE';
    headers?: Record<string, string>;
    /** Query parameters appended to the function URL. */
    query?: Record<string, string>;
}

export class FunctionsClient {
    constructor(private readonly http: Http) {}

    /**
     * Call a Go function at `/functions/v1/{ref}/{slug}`. The slug may carry a
     * sub-path (`'orders/42'`), which the function sees as `req.Path`. JSON
     * responses are parsed, text comes back as a string, anything else as a Blob.
     */
    async invoke<T = unknown>(slug: string, options: InvokeOptions = {}): Promise<Result<T>> {
        const headers: Record<string, string> = { ...options.headers };
        let body: BodyInit | undefined;
        const b = options.body;
        if (b !== undefined && b !== null) {
            if (
                typeof b === 'string' ||
                (typeof Blob !== 'undefined' && b instanceof Blob) ||
                (typeof FormData !== 'undefined' && b instanceof FormData) ||
                b instanceof ArrayBuffer ||
                (typeof URLSearchParams !== 'undefined' && b instanceof URLSearchParams)
            ) {
                body = b as BodyInit;
                if (typeof b === 'string' && !headers['Content-Type']) headers['Content-Type'] = 'text/plain;charset=UTF-8';
            } else {
                body = JSON.stringify(b);
                headers['Content-Type'] ??= 'application/json';
            }
        }
        const q = options.query ? `?${new URLSearchParams(options.query).toString()}` : '';
        const res = await this.http.raw(`/${encodePath(slug)}${q}`, {
            method: options.method ?? 'POST',
            headers,
            body,
        });
        if (!isResponse(res)) return res;
        if (!res.ok) return errorFrom(res);
        const type = res.headers.get('content-type') ?? '';
        if (type.includes('json') || type.startsWith('text/') || res.status === 204) {
            return ok((await readBody(res)) as T, res.status);
        }
        return ok((await res.blob()) as T, res.status);
    }
}

// ---------------------------------------------------------------------------
// Realtime
// ---------------------------------------------------------------------------

export type ChangeEvent = 'INSERT' | 'UPDATE' | 'DELETE';
/** Events a change subscription can ask for. SCHEMA fires on DDL (any table). */
export type SubscribeEvent = ChangeEvent | 'SCHEMA';

/** A committed row change, as published by the server. */
export interface Change<R extends object = Row> {
    project: string;
    table: string;
    type: ChangeEvent | 'SCHEMA';
    record: R | null;
    old_record: R | null;
    count: number;
    source: string;
    commit_timestamp: string;
}

export interface BroadcastMessage<P = unknown> {
    channel: string;
    event: string;
    payload: P;
}

/** One connection present on a channel: its connection id and the state it tracked. */
export interface PresenceMember {
    id: string;
    presence: Record<string, unknown> | null;
    [key: string]: unknown;
}
export type ChannelStatus = 'SUBSCRIBED' | 'CHANNEL_ERROR' | 'CLOSED' | 'TIMED_OUT';
export type ConnectionState = 'idle' | 'connecting' | 'open' | 'closed';

interface ChangeBinding {
    kind: 'change';
    id: string;
    table: string;
    events: SubscribeEvent[];
    filter?: string;
    callback: (change: Change) => void;
}
interface BroadcastBinding {
    kind: 'broadcast';
    event: string;
    callback: (message: BroadcastMessage) => void;
}
interface PresenceBinding {
    kind: 'presence';
    callback: (members: PresenceMember[]) => void;
}
type Binding = ChangeBinding | BroadcastBinding | PresenceBinding;

type ServerMessage =
    | { type: 'change'; id: string; change: Change }
    | { type: 'broadcast'; channel: string; event: string; payload: unknown }
    | { type: 'presence'; channel: string; members: PresenceMember[] }
    | { type: 'ack'; id?: string; channel?: string }
    | { type: 'error'; id?: string; channel?: string; message?: string; error?: { message?: string } | string }
    | { type: 'pong' };

let channelSeq = 0;

export class RealtimeChannel {
    readonly bindings: Binding[] = [];
    private statusCallback?: (status: ChannelStatus, err?: Error) => void;
    private presence: Record<string, unknown> | null = null;
    private subscribed = false;
    private pendingAcks = new Set<string>();
    private ackTimer: ReturnType<typeof setTimeout> | null = null;
    private seq = 0;
    private readonly uid = ++channelSeq;

    constructor(
        readonly name: string,
        private readonly socket: RealtimeClient,
    ) {}

    /** Row changes: `.on('change', { table: 'todos', event: 'INSERT' }, cb)`. `event` may be `*` or a list. */
    on<R extends object = Row>(
        type: 'change',
        filter: { table: string; event?: SubscribeEvent | '*' | SubscribeEvent[]; filter?: string },
        callback: (change: Change<R>) => void,
    ): this;
    /** Broadcast messages on this channel: `.on('broadcast', { event: 'cursor' }, cb)`. Use `*` for all events. */
    on<P = unknown>(type: 'broadcast', filter: { event: string }, callback: (message: BroadcastMessage<P>) => void): this;
    /** The members present on this channel, every time it changes. */
    on(type: 'presence', callback: (members: PresenceMember[]) => void): this;
    on(type: 'change' | 'broadcast' | 'presence', a: unknown, b?: unknown): this {
        if (type === 'presence') {
            this.bindings.push({ kind: 'presence', callback: a as PresenceBinding['callback'] });
        } else if (type === 'broadcast') {
            const f = a as { event?: string };
            this.bindings.push({ kind: 'broadcast', event: f.event ?? '*', callback: b as BroadcastBinding['callback'] });
        } else {
            const f = a as { table: string; event?: SubscribeEvent | '*' | SubscribeEvent[]; filter?: string };
            const ev = f.event ?? '*';
            const events: SubscribeEvent[] =
                ev === '*' ? ['INSERT', 'UPDATE', 'DELETE'] : Array.isArray(ev) ? ev : [ev];
            const binding: ChangeBinding = {
                kind: 'change',
                id: `c${this.uid}_${++this.seq}`,
                table: f.table,
                events,
                filter: f.filter,
                callback: b as ChangeBinding['callback'],
            };
            this.bindings.push(binding);
            if (this.subscribed) this.sendSubscribe(binding);
        }
        return this;
    }

    /** Start listening. The optional callback receives status updates. */
    subscribe(callback?: (status: ChannelStatus, err?: Error) => void): this {
        this.statusCallback = callback;
        this.subscribed = true;
        this.socket.attach(this);
        return this;
    }

    /** Send a broadcast message to everyone on this channel. */
    send(message: { event: string; payload?: unknown }): 'ok' | 'queued' {
        return this.socket.send({ type: 'broadcast', channel: this.name, event: message.event, payload: message.payload ?? {} });
    }

    /** Share your presence state on this channel. Call again to update it. */
    track(state: Record<string, unknown>): 'ok' | 'queued' {
        this.presence = state;
        return this.socket.send({ type: 'join', channel: this.name, presence: state });
    }

    /** Stop sharing presence (stays joined for broadcasts). */
    untrack(): 'ok' | 'queued' {
        this.presence = null;
        return this.socket.send({ type: 'join', channel: this.name, presence: null });
    }

    /** Stop listening and leave the channel. */
    unsubscribe(): void {
        this.socket.detach(this);
    }

    /** @internal Sends every subscription for this channel (on subscribe and after reconnects). */
    resubscribe(): void {
        this.pendingAcks.clear();
        if (this.ackTimer) clearTimeout(this.ackTimer);
        for (const b of this.bindings) if (b.kind === 'change') this.sendSubscribe(b);
        if (this.pendingAcks.size) {
            this.ackTimer = setTimeout(() => {
                this.ackTimer = null;
                if (this.pendingAcks.size) this.status('TIMED_OUT');
            }, 10_000);
        }
        if (this.presence || this.bindings.some((b) => b.kind !== 'change')) {
            this.socket.send({ type: 'join', channel: this.name, ...(this.presence ? { presence: this.presence } : {}) });
        }
        if (!this.pendingAcks.size) this.status('SUBSCRIBED');
    }

    /** @internal */
    teardown(): void {
        if (!this.subscribed) return;
        this.subscribed = false;
        if (this.ackTimer) clearTimeout(this.ackTimer);
        this.ackTimer = null;
        for (const b of this.bindings) if (b.kind === 'change') this.socket.send({ type: 'unsubscribe', id: b.id });
        if (this.presence || this.bindings.some((b) => b.kind !== 'change')) {
            this.socket.send({ type: 'leave', channel: this.name });
        }
        this.status('CLOSED');
    }

    /** @internal */
    handle(msg: ServerMessage): void {
        if (msg.type === 'change') {
            for (const b of this.bindings) if (b.kind === 'change' && b.id === msg.id) safe(() => b.callback(msg.change));
        } else if (msg.type === 'broadcast') {
            for (const b of this.bindings) {
                if (b.kind === 'broadcast' && (b.event === '*' || b.event === msg.event)) {
                    safe(() => b.callback({ channel: msg.channel, event: msg.event, payload: msg.payload }));
                }
            }
        } else if (msg.type === 'presence') {
            for (const b of this.bindings) if (b.kind === 'presence') safe(() => b.callback(msg.members ?? []));
        } else if (msg.type === 'ack' && msg.id && this.pendingAcks.delete(msg.id) && !this.pendingAcks.size) {
            this.status('SUBSCRIBED');
        } else if (msg.type === 'error') {
            if (msg.id) this.pendingAcks.delete(msg.id);
            const m = typeof msg.error === 'string' ? msg.error : (msg.error?.message ?? msg.message ?? 'Channel error');
            this.status('CHANNEL_ERROR', new Error(m));
        }
    }

    /** @internal */
    owns(msg: ServerMessage): boolean {
        if ('id' in msg && msg.id) return this.bindings.some((b) => b.kind === 'change' && b.id === msg.id);
        if ('channel' in msg && msg.channel) return msg.channel === this.name;
        return false;
    }

    /** @internal */
    status(status: ChannelStatus, err?: Error): void {
        if (this.statusCallback) safe(() => this.statusCallback?.(status, err));
    }

    private sendSubscribe(b: ChangeBinding): void {
        this.pendingAcks.add(b.id);
        this.socket.send({
            type: 'subscribe',
            id: b.id,
            table: b.table,
            events: b.events,
            ...(b.filter ? { filter: b.filter } : {}),
        });
    }
}

function safe(fn: () => void): void {
    try {
        fn();
    } catch (err) {
        console.error('[tidepool] realtime callback failed', err);
    }
}

/** One WebSocket per client, shared by all channels. Reconnects with backoff. */
export class RealtimeClient {
    private ws: WebSocket | null = null;
    private channels = new Set<RealtimeChannel>();
    private queue: string[] = [];
    private attempts = 0;
    private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
    private heartbeatTimer: ReturnType<typeof setInterval> | null = null;
    private pongTimer: ReturnType<typeof setTimeout> | null = null;
    private stateListeners = new Set<(state: ConnectionState) => void>();
    private messageListeners = new Set<(message: unknown, direction: 'in' | 'out') => void>();
    state: ConnectionState = 'idle';

    private opening = false;

    constructor(
        private readonly endpoint: string,
        private token: () => string,
        private readonly options: NonNullable<ClientOptions['realtime']> = {},
        private readonly auth: {
            /** Resolves once the token is fresh enough to connect with, or returns null when it already is. */
            ready?: () => Promise<unknown> | null;
            /** Called when the server closes the socket because its token expired. */
            expired?: () => Promise<unknown>;
        } = {},
    ) {}

    /** Listen for connection state changes. Returns an unsubscribe function. */
    onConnectionChange(callback: (state: ConnectionState) => void): () => void {
        this.stateListeners.add(callback);
        return () => this.stateListeners.delete(callback);
    }

    /** See every protocol message (for debugging and inspectors). Returns an unsubscribe function. */
    onMessage(callback: (message: unknown, direction: 'in' | 'out') => void): () => void {
        this.messageListeners.add(callback);
        return () => this.messageListeners.delete(callback);
    }

    /** All channels that are subscribed. */
    getChannels(): RealtimeChannel[] {
        return [...this.channels];
    }

    /**
     * Without a token: reconnect with the current one (called automatically on
     * sign in and sign out). With a refreshed token for the same user: hand it
     * to the open socket, which then stays open past the old token's expiry.
     */
    setAuth(token?: string): void {
        if (token !== undefined) {
            if (this.ws?.readyState === 1) this.send({ type: 'access_token', access_token: token });
            return;
        }
        if (this.ws) {
            this.clearTimers();
            this.ws.onclose = null;
            this.ws.close(1000, 'auth changed');
            this.ws = null;
            this.connect();
        }
    }

    /** @internal */
    attach(channel: RealtimeChannel): void {
        this.channels.add(channel);
        if (this.ws?.readyState === 1) channel.resubscribe();
        else this.connect();
    }

    /** @internal */
    detach(channel: RealtimeChannel): void {
        if (!this.channels.delete(channel)) return;
        channel.teardown();
        if (this.channels.size === 0) this.disconnect();
    }

    /** Close the socket and stop reconnecting. Channels are kept and resubscribe on the next `connect()`. */
    disconnect(): void {
        this.clearTimers();
        this.queue = [];
        if (this.ws) {
            this.ws.onclose = null;
            this.ws.close(1000);
            this.ws = null;
        }
        this.setState('closed');
    }

    /** Open the socket (subscribing a channel does this for you). */
    connect(): void {
        if (this.opening || (this.ws && (this.ws.readyState === 0 || this.ws.readyState === 1))) return;
        const ready = this.auth.ready?.();
        if (ready) {
            // Refresh an expired session first: the server refuses an expired token.
            this.opening = true;
            this.setState('connecting');
            void ready.finally(() => {
                this.opening = false;
                if (this.channels.size) this.connect();
            });
            return;
        }
        const WS = this.options.WebSocket ?? (globalThis as { WebSocket?: WebSocketConstructor }).WebSocket;
        if (!WS) {
            for (const c of this.channels) c.status('CHANNEL_ERROR', new Error('WebSocket is not available in this runtime'));
            return;
        }
        if (this.reconnectTimer) {
            clearTimeout(this.reconnectTimer);
            this.reconnectTimer = null;
        }

        const sep = this.endpoint.includes('?') ? '&' : '?';
        const token = this.token();
        const url = token ? `${this.endpoint}${sep}apikey=${encodeURIComponent(token)}` : this.endpoint;
        this.setState('connecting');

        let ws: WebSocket;
        try {
            ws = new WS(url);
        } catch (err) {
            for (const c of this.channels) c.status('CHANNEL_ERROR', err instanceof Error ? err : new Error(String(err)));
            this.scheduleReconnect();
            return;
        }
        this.ws = ws;

        ws.onopen = () => {
            this.attempts = 0;
            this.setState('open');
            this.startHeartbeat();
            for (const c of this.channels) c.resubscribe();
            const queued = this.queue;
            this.queue = [];
            for (const m of queued) ws.send(m);
        };
        ws.onmessage = (event: MessageEvent) => {
            let msg: ServerMessage;
            try {
                msg = parseJson(typeof event.data === 'string' ? event.data : String(event.data)) as ServerMessage;
            } catch {
                return;
            }
            for (const l of this.messageListeners) safe(() => l(msg, 'in'));
            if (msg.type === 'pong') {
                if (this.pongTimer) clearTimeout(this.pongTimer);
                this.pongTimer = null;
                return;
            }
            for (const c of this.channels) if (c.owns(msg)) c.handle(msg);
        };
        ws.onerror = () => {
            // onclose follows and schedules the reconnect.
        };
        ws.onclose = (event: CloseEvent) => {
            this.ws = null;
            this.clearTimers();
            this.setState('closed');
            if (this.channels.size === 0) return;
            for (const c of this.channels) c.status('CLOSED', event.reason ? new Error(event.reason) : undefined);
            if (event.code === 4001 && this.auth.expired) {
                // The token expired: refresh the session, then reconnect right away.
                this.attempts = 0;
                this.opening = true;
                void this.auth.expired().finally(() => {
                    this.opening = false;
                    if (this.channels.size) this.connect();
                });
                return;
            }
            this.scheduleReconnect();
        };
    }

    /** @internal */
    send(message: Record<string, unknown>): 'ok' | 'queued' {
        const data = JSON.stringify(message);
        for (const l of this.messageListeners) safe(() => l(message, 'out'));
        if (this.ws?.readyState === 1) {
            this.ws.send(data);
            return 'ok';
        }
        // Subscriptions are re-sent on open and a new socket uses the current token; only queue the rest.
        if (!['subscribe', 'join', 'unsubscribe', 'leave', 'access_token'].includes(String(message.type))) {
            this.queue.push(data);
        }
        if (this.channels.size) this.connect();
        return 'queued';
    }

    private scheduleReconnect(): void {
        if (this.reconnectTimer) return;
        const max = this.options.maxReconnectDelayMs ?? 30_000;
        const base = Math.min(max, 1000 * 2 ** Math.min(this.attempts, 5));
        const delay = Math.round(base / 2 + Math.random() * (base / 2));
        this.attempts++;
        this.reconnectTimer = setTimeout(() => {
            this.reconnectTimer = null;
            this.connect();
        }, delay);
    }

    private startHeartbeat(): void {
        if (this.heartbeatTimer) clearInterval(this.heartbeatTimer);
        const every = this.options.heartbeatIntervalMs ?? 25_000;
        this.heartbeatTimer = setInterval(() => {
            if (this.ws?.readyState !== 1) return;
            this.ws.send(JSON.stringify({ type: 'ping' }));
            if (this.pongTimer) return;
            this.pongTimer = setTimeout(() => {
                // No pong: the connection is dead even if the socket has not noticed yet.
                this.pongTimer = null;
                this.ws?.close(4000, 'heartbeat timeout');
            }, Math.min(10_000, every));
        }, every);
    }

    private clearTimers(): void {
        if (this.heartbeatTimer) clearInterval(this.heartbeatTimer);
        if (this.pongTimer) clearTimeout(this.pongTimer);
        if (this.reconnectTimer) clearTimeout(this.reconnectTimer);
        this.heartbeatTimer = this.pongTimer = this.reconnectTimer = null;
    }

    private setState(state: ConnectionState): void {
        if (this.state === state) return;
        this.state = state;
        for (const l of this.stateListeners) safe(() => l(state));
    }
}

// ---------------------------------------------------------------------------
// The client
// ---------------------------------------------------------------------------

export class TidepoolClient {
    readonly url: string;
    readonly ref: string;
    readonly auth: AuthClient;
    readonly storage: StorageClient;
    readonly functions: FunctionsClient;
    readonly realtime: RealtimeClient;
    private readonly rest: Http;
    private readonly api: Http;
    private key: string;
    private userToken: string | null = null;

    constructor(url: string, ref: string, key: string, options: ClientOptions = {}) {
        this.url = url.replace(/\/+$/, '');
        this.ref = ref;
        this.key = key;
        const fetcher = options.fetch ?? ((...args: Parameters<typeof fetch>) => globalThis.fetch(...args));
        const extra = options.headers ?? {};
        const headers = (): Record<string, string> => {
            const token = this.bearer();
            return token ? { ...extra, Authorization: `Bearer ${token}` } : { ...extra };
        };
        const keyHeaders = (): Record<string, string> => ({ ...extra, Authorization: `Bearer ${this.key}` });
        const tokens: TokenHooks = {
            prepare: () => this.auth.prepare(),
            unauthorized: (used) => this.auth.unauthorized(used),
        };
        const r = encodeURIComponent(ref);
        this.rest = new Http(`${this.url}/rest/v1/${r}`, fetcher, headers, tokens);
        this.api = new Http(`${this.url}/api/v1/projects/${r}`, fetcher, headers, tokens);
        this.storage = new StorageClient(new Http(`${this.url}/storage/v1/${r}`, fetcher, headers, tokens), this.api);
        this.functions = new FunctionsClient(new Http(`${this.url}/functions/v1/${r}`, fetcher, headers, tokens));
        this.realtime = new RealtimeClient(
            options.realtime?.url ?? `${this.url.replace(/^http/, 'ws')}/realtime/v1/${r}`,
            () => this.bearer(),
            options.realtime,
            {
                ready: () => this.auth.pendingRefresh(),
                expired: () => this.auth.refreshSession(),
            },
        );
        const authUrl = `${this.url}/auth/v1/${r}`;
        this.auth = new AuthClient(new Http(authUrl, fetcher, headers, tokens), new Http(authUrl, fetcher, keyHeaders), ref, options.auth, (token, event) => {
            const changed = token !== this.userToken;
            this.userToken = token;
            if (!changed) return;
            if (event === 'TOKEN_REFRESHED' && token) this.realtime.setAuth(token);
            else this.realtime.setAuth();
        });
        this.userToken = this.auth.accessToken;
    }

    /** The token sent as `Authorization: Bearer`: the signed-in user's JWT, else the key. */
    private bearer(): string {
        return this.userToken ?? this.key;
    }

    /** Replace the API key (for example, a refreshed dashboard token). */
    setKey(key: string): void {
        this.key = key;
        if (!this.userToken) this.realtime.setAuth();
    }

    /** Query a table or view through the REST API. */
    from<R extends object = Row>(table: string): TableClient<R> {
        return new TableClient<R>(this.rest, `/${encodeURIComponent(table)}`);
    }

    /**
     * Run one or more SQL statements through the management API. Needs a key
     * with the `sql` scope (a service key); never ship that key to browsers.
     * On failure, `error.statement_index` points at the failing statement and
     * `error.details.results` holds the results of the statements before it.
     */
    async sql(query: string, params?: unknown[]): Promise<Result<SqlResult[]>> {
        const res = await this.api.json<{ results: SqlResult[] }>('/sql', {
            method: 'POST',
            json: params?.length ? { query, params } : { query },
        });
        if (res.error) return res;
        return ok(res.data?.results ?? [], res.status);
    }

    /** Create (or reuse) a realtime channel. Call `.subscribe()` to start it. */
    channel(name: string): RealtimeChannel {
        const existing = this.realtime.getChannels().find((c) => c.name === name);
        return existing ?? new RealtimeChannel(name, this.realtime);
    }

    /** Unsubscribe a channel. The socket closes when no channels are left. */
    removeChannel(channel: RealtimeChannel): void {
        channel.unsubscribe();
    }

    /** Unsubscribe every channel and close the socket. */
    removeAllChannels(): void {
        for (const c of this.realtime.getChannels()) c.unsubscribe();
        this.realtime.disconnect();
    }

    /** All subscribed channels. */
    getChannels(): RealtimeChannel[] {
        return this.realtime.getChannels();
    }
}

/**
 * Create a client for one project.
 *
 * ```ts
 * const tp = createClient('https://tidepool.example.com', 'abcdefghijklmnopqrst', 'tp_anon_...')
 * ```
 */
export function createClient(url: string, ref: string, key: string, options: ClientOptions = {}): TidepoolClient {
    return new TidepoolClient(url, ref, key, options);
}

export default createClient;
