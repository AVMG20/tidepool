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

async function readBody(res: Response): Promise<unknown> {
    if (res.status === 204) return null;
    const type = res.headers.get('content-type') ?? '';
    const text = await res.text().catch(() => '');
    if (!text) return null;
    if (type.includes('json') || /^[[{]/.test(text.trim())) {
        try {
            return JSON.parse(text);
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

interface RequestInitish {
    method?: string;
    headers?: Record<string, string>;
    body?: BodyInit | null;
    signal?: AbortSignal;
}

class Http {
    constructor(
        readonly url: string,
        private readonly fetcher: typeof fetch,
        private readonly headers: () => Record<string, string>,
    ) {}

    async raw(path: string, init: RequestInitish = {}): Promise<Response | Failure> {
        try {
            return await this.fetcher(this.url + path, {
                method: init.method ?? 'GET',
                headers: { ...this.headers(), ...init.headers },
                body: init.body ?? null,
                signal: init.signal,
            });
        } catch (err) {
            return networkError(err);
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
        if (!(res instanceof Response)) return res;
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

    /** Choose the columns to return (comma separated, `*` for all). On writes, chooses the returned columns. */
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

    /** Sort by a column. Call again to add more sort keys. */
    order(column: string, options: { ascending?: boolean } = {}): this {
        this.orders.push(options.ascending === false ? `${column}.desc` : column);
        return this;
    }

    /** Return at most `count` rows (the server caps this at 1000, default 100). */
    limit(count: number): this {
        this.params.set('limit', String(Math.max(0, Math.floor(count))));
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
        if (!(res instanceof Response)) return res;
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

export interface User {
    id: string;
    email: string;
    data?: Record<string, unknown>;
    created_at?: string;
    [key: string]: unknown;
}

export interface Session {
    access_token: string;
    token_type: string;
    expires_in: number;
    /** Unix time in seconds. */
    expires_at: number;
    user: User;
}

export type AuthEvent = 'INITIAL_SESSION' | 'SIGNED_IN' | 'SIGNED_OUT' | 'USER_UPDATED' | 'TOKEN_EXPIRED';
export type AuthListener = (event: AuthEvent, session: Session | null) => void;

interface TokenResponse {
    access_token: string;
    token_type?: string;
    expires_in?: number;
    user: User;
}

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

export class AuthClient {
    private session: Session | null = null;
    private listeners = new Set<AuthListener>();
    private readonly storage?: StorageLike;
    private readonly storageKey: string;

    constructor(
        private readonly http: Http,
        ref: string,
        options: ClientOptions['auth'] = {},
        private readonly onToken: (token: string | null) => void,
    ) {
        this.storageKey = options.storageKey ?? `tidepool.auth.${ref}`;
        const persist = options.persistSession ?? true;
        this.storage = persist ? (options.storage ?? browserStorage()) : undefined;
        this.session = this.load();

        const w = globalThis as { addEventListener?: (type: string, cb: (e: { key: string | null }) => void) => void };
        if (this.storage && typeof w.addEventListener === 'function' && !options.storage) {
            w.addEventListener('storage', (e) => {
                if (e.key !== this.storageKey) return;
                const next = this.load();
                const signedIn = !!next && next.access_token !== this.session?.access_token;
                this.session = next;
                this.onToken(next?.access_token ?? null);
                this.emit(next ? (signedIn ? 'SIGNED_IN' : 'USER_UPDATED') : 'SIGNED_OUT');
            });
        }
    }

    /** The current access token, if a user is signed in and the session has not expired. */
    get accessToken(): string | null {
        return this.current()?.access_token ?? null;
    }

    /** Create a user with email and password. Signs the user in when the server returns a session. */
    async signUp(credentials: {
        email: string;
        password: string;
        options?: { data?: Record<string, unknown> };
    }): Promise<Result<{ user: User; session: Session | null }>> {
        const res = await this.http.json<TokenResponse | User | { user: User }>('/signup', {
            method: 'POST',
            json: { email: credentials.email, password: credentials.password, data: credentials.options?.data },
        });
        if (res.error) return res;
        const body = res.data as Partial<TokenResponse> & Partial<User> & { user?: User };
        if (body.access_token && body.user) {
            const session = this.store(body as TokenResponse);
            return ok({ user: session.user, session }, res.status);
        }
        const user = (body.user ?? body) as User;
        return ok({ user, session: null }, res.status);
    }

    /** Sign in with email and password. The session is kept and used for every later request. */
    async signInWithPassword(credentials: {
        email: string;
        password: string;
    }): Promise<Result<{ user: User; session: Session }>> {
        const res = await this.http.json<TokenResponse>('/token', {
            method: 'POST',
            json: { email: credentials.email, password: credentials.password },
        });
        if (res.error) return res;
        const session = this.store(res.data);
        return ok({ user: session.user, session }, res.status);
    }

    /** Fetch the signed-in user from the server (validates the access token). */
    async getUser(jwt?: string): Promise<Result<{ user: User }>> {
        const token = jwt ?? this.accessToken;
        if (!token) return fail({ code: 'no_session', message: 'No user is signed in' }, 401);
        const res = await this.http.json<User | { user: User }>('/user', {
            headers: { Authorization: `Bearer ${token}` },
        });
        if (res.error) return res;
        const user = (res.data && 'user' in res.data ? res.data.user : res.data) as User;
        if (!jwt && this.session) {
            this.session = { ...this.session, user };
            this.save();
            this.emit('USER_UPDATED');
        }
        return ok({ user }, res.status);
    }

    /** The current session from memory or storage. Expired sessions are dropped. */
    async getSession(): Promise<Success<{ session: Session | null }>> {
        return ok({ session: this.current() }, 200);
    }

    /** Use an access token you obtained elsewhere (for example, from a server). */
    async setSession(accessToken: string): Promise<Result<{ user: User; session: Session }>> {
        const res = await this.getUser(accessToken);
        if (res.error) return res;
        const exp = decodeExp(accessToken);
        const now = Math.floor(Date.now() / 1000);
        const session = this.store({
            access_token: accessToken,
            token_type: 'bearer',
            expires_in: exp ? exp - now : 3600,
            user: res.data.user,
        });
        return ok({ user: session.user, session }, res.status);
    }

    /** Forget the session. Tokens are stateless JWTs, so this only clears it locally. */
    async signOut(): Promise<Success<null>> {
        const had = this.session !== null;
        this.session = null;
        this.storage?.removeItem(this.storageKey);
        this.onToken(null);
        if (had) this.emit('SIGNED_OUT');
        return ok(null, 200);
    }

    /** Listen for sign in and sign out. The callback fires once right away with `INITIAL_SESSION`. */
    onAuthStateChange(callback: AuthListener): { data: { subscription: { unsubscribe: () => void } } } {
        this.listeners.add(callback);
        queueMicrotask(() => {
            if (this.listeners.has(callback)) callback('INITIAL_SESSION', this.current());
        });
        return { data: { subscription: { unsubscribe: () => this.listeners.delete(callback) } } };
    }

    private current(): Session | null {
        if (this.session && this.session.expires_at <= Math.floor(Date.now() / 1000)) {
            this.session = null;
            this.storage?.removeItem(this.storageKey);
            this.onToken(null);
            this.emit('TOKEN_EXPIRED');
            this.emit('SIGNED_OUT');
        }
        return this.session;
    }

    private store(t: TokenResponse): Session {
        const expiresIn = t.expires_in ?? decodeExpiresIn(t.access_token) ?? 3600;
        this.session = {
            access_token: t.access_token,
            token_type: t.token_type ?? 'bearer',
            expires_in: expiresIn,
            expires_at: Math.floor(Date.now() / 1000) + expiresIn,
            user: t.user,
        };
        this.save();
        this.onToken(this.session.access_token);
        this.emit('SIGNED_IN');
        return this.session;
    }

    private save(): void {
        if (this.session) this.storage?.setItem(this.storageKey, JSON.stringify(this.session));
    }

    private load(): Session | null {
        try {
            const raw = this.storage?.getItem(this.storageKey);
            if (!raw) return null;
            const s = JSON.parse(raw) as Session;
            return s && typeof s.access_token === 'string' && s.expires_at > Date.now() / 1000 ? s : null;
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
    return exp ? exp - Math.floor(Date.now() / 1000) : null;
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

export interface BucketOptions {
    public?: boolean;
    /** Largest accepted upload in bytes. */
    file_size_limit?: number | null;
    /** Accepted MIME types such as `image/png` or `image/*`. */
    allowed_mime_types?: string[] | null;
}

export interface Bucket {
    name: string;
    public: boolean;
    file_size_limit?: number | null;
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
        options: { contentType?: string; upsert?: boolean; cacheControl?: string } = {},
    ): Promise<Result<{ path: string } & Record<string, unknown>>> {
        const headers: Record<string, string> = { Accept: 'application/json' };
        const type =
            options.contentType ?? (typeof Blob !== 'undefined' && body instanceof Blob && body.type ? body.type : '');
        headers['Content-Type'] = type || (typeof body === 'string' ? 'text/plain;charset=UTF-8' : 'application/octet-stream');
        if (options.cacheControl) headers['Cache-Control'] = options.cacheControl;

        const res = await this.storage.raw(this.objectPath(path), {
            method: 'PUT',
            headers,
            body: body as BodyInit,
        });
        if (!(res instanceof Response)) return res;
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
        if (!(res instanceof Response)) return res;
        if (!res.ok) return errorFrom(res);
        return ok(await res.blob(), res.status);
    }

    /** Delete files. Resolves to the paths that were removed. */
    async remove(paths: string[]): Promise<Result<string[]>> {
        const removed: string[] = [];
        for (const path of paths) {
            const res = await this.storage.raw(this.objectPath(path), { method: 'DELETE' });
            if (!(res instanceof Response)) return res;
            if (!res.ok && res.status !== 404) return errorFrom(res);
            removed.push(path);
        }
        return ok(removed, 200);
    }

    /** List objects under a prefix. Uses the management API, so it needs a service key. */
    async list(prefix = ''): Promise<Result<StorageObject[]>> {
        const q = prefix ? `?prefix=${encodeURIComponent(prefix)}` : '';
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
     * Create a bucket (service key). Public buckets are readable without a
     * key. Optionally cap the file size (bytes) and allowed MIME types
     * (`image/*` style wildcards work).
     */
    async createBucket(name: string, options: BucketOptions = {}): Promise<Result<Bucket>> {
        return this.api.json<Bucket>('/buckets', {
            method: 'POST',
            json: { name, ...options, public: !!options.public },
        });
    }

    /** Change a bucket's visibility or limits (service key). */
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
        if (!(res instanceof Response)) return res;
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

    constructor(
        private readonly endpoint: string,
        private token: () => string,
        private readonly options: NonNullable<ClientOptions['realtime']> = {},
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

    /** Reconnect with a new token (called automatically on sign in and sign out). */
    setAuth(): void {
        if (this.ws) {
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
        if (this.ws && (this.ws.readyState === 0 || this.ws.readyState === 1)) return;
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
                msg = JSON.parse(typeof event.data === 'string' ? event.data : String(event.data)) as ServerMessage;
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
        // Subscriptions are re-sent on open; only queue the rest.
        if (message.type !== 'subscribe' && message.type !== 'join' && message.type !== 'unsubscribe' && message.type !== 'leave') {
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
        const r = encodeURIComponent(ref);
        this.rest = new Http(`${this.url}/rest/v1/${r}`, fetcher, headers);
        this.api = new Http(`${this.url}/api/v1/projects/${r}`, fetcher, headers);
        this.storage = new StorageClient(new Http(`${this.url}/storage/v1/${r}`, fetcher, headers), this.api);
        this.functions = new FunctionsClient(new Http(`${this.url}/functions/v1/${r}`, fetcher, headers));
        this.realtime = new RealtimeClient(
            options.realtime?.url ?? `${this.url.replace(/^http/, 'ws')}/realtime/v1/${r}`,
            () => this.bearer(),
            options.realtime,
        );
        this.auth = new AuthClient(new Http(`${this.url}/auth/v1/${r}`, fetcher, headers), ref, options.auth, (token) => {
            const changed = token !== this.userToken;
            this.userToken = token;
            if (changed) this.realtime.setAuth();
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
