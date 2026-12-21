/**
 * @tidepool/js: the JavaScript client for Tidepool.
 *
 * One client per project. Every method resolves to `{ data, error }` and never
 * throws for API or network errors. Query builders are thenable, so you can
 * `await` them directly or call `.then()`.
 */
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
/**
 * JSON.parse, but integers beyond 2^53 stay exact as strings of digits. Rounded,
 * such an id would point at another row.
 */
export declare function parseJson(text: string): unknown;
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
declare class Http {
    readonly url: string;
    private readonly fetcher;
    private readonly headers;
    private readonly tokens?;
    constructor(url: string, fetcher: typeof fetch, headers: () => Record<string, string>, tokens?: TokenHooks | undefined);
    raw(path: string, init?: RequestInitish): Promise<Response | Failure>;
    private send;
    json<T>(path: string, init?: RequestInitish & {
        json?: unknown;
    }): Promise<Result<T>>;
}
export type FilterOperator = 'eq' | 'neq' | 'gt' | 'gte' | 'lt' | 'lte' | 'like' | 'ilike' | 'is' | 'in';
export type Metric = 'cosine' | 'l2' | 'dot';
type Method = 'GET' | 'POST' | 'PATCH' | 'DELETE';
export interface RelatedOptions {
    /** The related table to apply this to, by its name in `select()`; `'comments.author'` when nested. */
    referencedTable?: string;
}
/**
 * A chainable, thenable request against one table. Add filters, ordering and
 * paging, then `await` it.
 */
export declare class QueryBuilder<T = Row[]> implements PromiseLike<Result<T>> {
    protected readonly http: Http;
    protected readonly path: string;
    protected method: Method;
    protected body?: unknown | undefined;
    protected params: URLSearchParams;
    protected orders: string[];
    protected countExact: boolean;
    protected headOnly: boolean;
    protected cardinality: 'many' | 'single' | 'maybe';
    protected signal?: AbortSignal;
    constructor(http: Http, path: string, method: Method, body?: unknown | undefined);
    /**
     * Choose the columns to return (comma separated, `*` for all). On writes, chooses the returned columns.
     *
     * Related tables go along through their foreign keys: `'id, title, comments(id, body), author:profiles(name)'`.
     * Filters reach them with a dot: `.eq('comments.approved', true)`.
     */
    select<R = Row>(columns?: string, options?: {
        count?: 'exact';
        head?: boolean;
    }): QueryBuilder<R[]>;
    private filter;
    /** `column = value` */
    eq(column: string, value: unknown): this;
    /** `column <> value` */
    neq(column: string, value: unknown): this;
    /** `column > value` */
    gt(column: string, value: unknown): this;
    /** `column >= value` */
    gte(column: string, value: unknown): this;
    /** `column < value` */
    lt(column: string, value: unknown): this;
    /** `column <= value` */
    lte(column: string, value: unknown): this;
    /** Case-sensitive pattern match. Use `%` as the wildcard. */
    like(column: string, pattern: string): this;
    /** Case-insensitive pattern match. Use `%` as the wildcard. */
    ilike(column: string, pattern: string): this;
    /** `column IS NULL`, `IS TRUE` or `IS FALSE`. */
    is(column: string, value: null | boolean): this;
    /** `column IN (values...)` */
    in(column: string, values: readonly unknown[]): this;
    /** Negates an operator: `.not('status', 'eq', 'draft')`, `.not('deleted_at', 'is', null)`. */
    not(column: string, operator: FilterOperator, value: unknown): this;
    /** Adds any filter by operator name: `.match('age', 'gte', 18)`. */
    match(column: string, operator: FilterOperator | `not.${FilterOperator}`, value: unknown): this;
    /** Sort by a column. Call again to add more sort keys. `referencedTable` sorts the related rows of a `select()`. */
    order(column: string, options?: {
        ascending?: boolean;
    } & RelatedOptions): this;
    /**
     * Return at most `count` rows (the server caps this at 1000, default 100).
     * `referencedTable` limits the related rows of each row instead.
     */
    limit(count: number, options?: RelatedOptions): this;
    /** Skip `count` rows. */
    offset(count: number): this;
    /** Return rows `from` to `to`, both inclusive and 0-based. */
    range(from: number, to: number): this;
    /** Resolve to one row; fails unless exactly one row matches. */
    single<R = T extends (infer U)[] ? U : T>(): QueryBuilder<R>;
    /** Resolve to one row or null; fails if more than one row matches. */
    maybeSingle<R = T extends (infer U)[] ? U : T>(): QueryBuilder<R | null>;
    /** Cancel the request with an AbortSignal. */
    abortSignal(signal: AbortSignal): this;
    /** The URL this builder will call (handy for debugging and docs). */
    toURL(): string;
    protected query(): string;
    then<A = Result<T>, B = never>(onfulfilled?: ((value: Result<T>) => A | PromiseLike<A>) | null, onrejected?: ((reason: unknown) => B | PromiseLike<B>) | null): PromiseLike<A | B>;
    protected execute(): Promise<Result<T>>;
}
export interface NearestOptions {
    /** How many neighbours to return. Default 10. */
    k?: number;
    /** The distance function. Default `cosine`. */
    metric?: Metric;
}
/** Entry point for one table: `tp.from('todos')`. */
export declare class TableClient<R extends object = Row> {
    private readonly http;
    private readonly path;
    constructor(http: Http, path: string);
    /** Read rows. */
    select<T extends object = R>(columns?: string, options?: {
        count?: 'exact';
        head?: boolean;
    }): QueryBuilder<T[]>;
    /** Insert one row or many. Resolves to the inserted rows. */
    insert<T extends object = R>(values: Partial<T> | Partial<T>[]): QueryBuilder<T[]>;
    /** Update the rows matched by the filters you chain. Resolves to the updated rows. */
    update<T extends object = R>(values: Partial<T>): QueryBuilder<T[]>;
    /** Delete the rows matched by the filters you chain. Resolves to the deleted rows. */
    delete<T extends object = R>(): QueryBuilder<T[]>;
    /**
     * Vector similarity search on an `F32_BLOB(n)` column. Resolves to the
     * nearest rows, closest first, each with a `_distance` field. Chain
     * filters and `.select()` to narrow the candidates.
     */
    nearest<T extends object = R>(column: string, vector: readonly number[] | Float32Array, options?: NearestOptions): QueryBuilder<(T & {
        _distance: number;
    })[]>;
}
/** The outcome of one SQL statement. */
export interface SqlResult {
    statement: string;
    columns: string[];
    rows: unknown[][];
    rows_affected: number;
    last_insert_id: number;
    duration_ms: number;
}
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
/**
 * Signs end users in and keeps them signed in. A session holds a short-lived
 * access token and a refresh token; the client refreshes shortly before the
 * access token expires, when it loads an expired one, and once after a 401.
 * Tabs share the session through storage and take turns refreshing (Web
 * Locks), so one refresh serves them all.
 */
export declare class AuthClient {
    private readonly http;
    private readonly keyHttp;
    private readonly onToken;
    private session;
    private listeners;
    private readonly storage?;
    private readonly storageKey;
    private readonly shared;
    private refreshing;
    private readonly exchanges;
    private timer;
    private failures;
    private retryAt;
    private epoch;
    private initial;
    constructor(http: Http, keyHttp: Http, ref: string, options: ClientOptions['auth'], onToken: (token: string | null, event: AuthEvent) => void);
    /** The current access token, if a user is signed in and it has not expired. */
    get accessToken(): string | null;
    /**
     * Create a user with email and password. `options.data` fills columns of
     * their row in the `users` table (`name`, `avatar_url` and the columns you
     * added); keys that aren't columns, or that end users may not set
     * (read-only columns such as `role`), fail with a 400 and nothing is
     * created. Signs the user in when the server returns a session.
     */
    signUp(credentials: {
        email: string;
        password: string;
        options?: {
            data?: Record<string, unknown>;
        };
    }): Promise<Result<{
        user: User;
        session: Session | null;
    }>>;
    /** Sign in with email and password. The session is kept, used for every later request and refreshed as needed. */
    signInWithPassword(credentials: {
        email: string;
        password: string;
    }): Promise<Result<{
        user: User;
        session: Session;
    }>>;
    /**
     * Start signing in with an OAuth provider enabled on the project ("github",
     * "google", "discord" or a custom connection's slug). In a browser this
     * navigates away; the user comes back to `redirectTo` with `?code=`, which
     * `exchangeCodeForSession` turns into a session. `redirectTo` must be on
     * the project's redirect allowlist.
     */
    signInWithOAuth(credentials: {
        provider: string;
        options?: OAuthOptions;
    }): Promise<Result<{
        provider: string;
        url: string;
    }>>;
    /**
     * Connect another OAuth provider to the signed-in user, so they can sign
     * in with it too. Works like `signInWithOAuth`: the user comes back to
     * `redirectTo` with `?code=`, and `exchangeCodeForSession` gives a session
     * for the same user. Fails with `identity_already_linked` (in the redirect
     * URL) when that provider account belongs to another user.
     */
    linkIdentity(credentials: {
        provider: string;
    } & OAuthOptions & {
        options?: OAuthOptions;
    }): Promise<Result<{
        provider: string;
        url: string;
    }>>;
    /**
     * Disconnect an OAuth provider from the signed-in user. Refused when it is
     * their only way to sign in (no password and no other provider).
     */
    unlinkIdentity(provider: string | {
        provider: string;
    }): Promise<Result<{
        user: User;
    }>>;
    private startPkce;
    private go;
    private updateStoredUser;
    /**
     * Finish an OAuth sign-in: trade the one-time `code` from the redirect URL
     * for a session. The code works once, within five minutes, and only with
     * the verifier `signInWithOAuth` stored in this browser.
     */
    exchangeCodeForSession(code: string): Promise<Result<{
        user: User;
        session: Session;
    }>>;
    private exchange;
    private get verifierKey();
    /**
     * Fetch the signed-in user from the server (validates the access token).
     * The user carries their `users` row: `user.name`, `user.avatar_url` and
     * your own columns (hidden columns excepted), and their `identities`.
     */
    getUser(jwt?: string): Promise<Result<{
        user: User;
    }>>;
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
    updateUser(attributes: {
        data: Record<string, unknown>;
    }): Promise<Result<{
        user: User;
        session: Session | null;
    }>>;
    updateUser(attributes: {
        password: string;
        currentPassword?: string;
        data?: Record<string, unknown>;
    }): Promise<Result<{
        user: User;
        session: Session;
    }>>;
    /**
     * The current session from memory or storage. An expired access token is
     * refreshed first; the session is null when that fails for good.
     */
    getSession(): Promise<Success<{
        session: Session | null;
    }>>;
    /** Use tokens you obtained elsewhere (for example, from a server). */
    setSession(accessToken: string, refreshToken?: string): Promise<Result<{
        user: User;
        session: Session;
    }>>;
    /**
     * Get a new access token (and refresh token) now. The client does this by
     * itself; call it to pick up changes made on the server. Fails, and signs
     * the user out, when the session has ended (signed out elsewhere, revoked,
     * or unused for 30 days).
     */
    refreshSession(event?: AuthEvent): Promise<Result<{
        user: User;
        session: Session;
    }>>;
    /**
     * Sign out: ends the session on the server and forgets it here. With
     * `scope: 'global'` every device of the user is signed out; with
     * `'others'` every device but this one.
     */
    signOut(options?: {
        scope?: 'local' | 'global' | 'others';
    }): Promise<Result<null>>;
    /** Listen for auth events. The callback fires once right away with `INITIAL_SESSION`. */
    onAuthStateChange(callback: AuthListener): {
        data: {
            subscription: {
                unsubscribe: () => void;
            };
        };
    };
    /** @internal Refreshes before a request when the access token is (about to be) expired. */
    prepare(): Promise<void>;
    /**
     * @internal The refresh in flight, or a new one when the session is stale;
     * null when there is nothing to wait for (including while backing off
     * after a failed attempt).
     */
    pendingRefresh(): Promise<unknown> | null;
    /** @internal After a 401 with the user's token: refresh once and say whether to retry. */
    unauthorized(used: string | undefined): Promise<boolean>;
    /** @internal Whether the session needs a refresh before it is used. */
    stale(): boolean;
    private current;
    private refresh;
    private store;
    /** Takes over a session another tab stored (or removed). */
    private adopt;
    private clear;
    /** Sets the timer for the next refresh. */
    private schedule;
    private retryLater;
    private save;
    private load;
    private emit;
}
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
export declare class BucketClient {
    private readonly storage;
    private readonly api;
    readonly bucket: string;
    constructor(storage: Http, api: Http, bucket: string);
    private objectPath;
    /**
     * Upload a file. A file already stored at `path` is replaced. The content
     * type comes from `contentType`, the Blob's type, or is sniffed by the
     * server. `upsert` is accepted for supabase-js compatibility; Tidepool
     * always replaces.
     */
    upload(path: string, body: UploadBody, options?: {
        contentType?: string;
        upsert?: boolean;
    }): Promise<Result<{
        path: string;
    } & Record<string, unknown>>>;
    /** Download a file as a Blob. Pass `transform` to download a resized image. */
    download(path: string, options?: {
        transform?: TransformOptions;
    }): Promise<Result<Blob>>;
    /** Delete files. Resolves to the paths that were removed. */
    remove(paths: string[]): Promise<Result<string[]>>;
    /**
     * List objects under a prefix, at most 1000 at a time; page with `limit`
     * and `offset`. Uses the management API: a service key lists any bucket,
     * the anon key only public ones.
     */
    list(prefix?: string, options?: {
        limit?: number;
        offset?: number;
    }): Promise<Result<StorageObject[]>>;
    /**
     * The public URL of an object in a public bucket. With `transform`, the
     * URL points at the image renderer.
     */
    getPublicUrl(path: string, options?: {
        transform?: TransformOptions;
        download?: boolean;
    }): {
        data: {
            publicUrl: string;
        };
    };
}
export declare class StorageClient {
    private readonly http;
    private readonly api;
    constructor(http: Http, api: Http);
    /** Work with the objects in one bucket. */
    from(bucket: string): BucketClient;
    /** List buckets (service key). */
    listBuckets(): Promise<Result<Bucket[]>>;
    /**
     * Create a bucket (service key). By default signed-in users read and
     * write only their own folder, `${user.id}/...`; set `read_access` and
     * `write_access` (or `public: true`) to open it up. Optionally cap the
     * file size (bytes), allowed MIME types (`image/*` style wildcards work)
     * and per-user limits.
     */
    createBucket(name: string, options?: BucketOptions): Promise<Result<Bucket>>;
    /** Change a bucket's access rules or limits (service key). */
    updateBucket(name: string, options: BucketOptions): Promise<Result<Bucket>>;
    /** Delete a bucket and its objects (service key). */
    deleteBucket(name: string): Promise<Result<null>>;
}
export interface InvokeOptions {
    /** A JSON-serializable value, string, Blob, FormData or ArrayBuffer. Objects are sent as JSON. */
    body?: unknown;
    /** HTTP method. Default `POST`. */
    method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE';
    headers?: Record<string, string>;
    /** Query parameters appended to the function URL. */
    query?: Record<string, string>;
}
export declare class FunctionsClient {
    private readonly http;
    constructor(http: Http);
    /**
     * Call a Go function at `/functions/v1/{ref}/{slug}`. The slug may carry a
     * sub-path (`'orders/42'`), which the function sees as `req.Path`. JSON
     * responses are parsed, text comes back as a string, anything else as a Blob.
     */
    invoke<T = unknown>(slug: string, options?: InvokeOptions): Promise<Result<T>>;
}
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
type ServerMessage = {
    type: 'change';
    id: string;
    change: Change;
} | {
    type: 'broadcast';
    channel: string;
    event: string;
    payload: unknown;
} | {
    type: 'presence';
    channel: string;
    members: PresenceMember[];
} | {
    type: 'ack';
    id?: string;
    channel?: string;
} | {
    type: 'error';
    id?: string;
    channel?: string;
    message?: string;
    error?: {
        message?: string;
    } | string;
} | {
    type: 'pong';
};
export declare class RealtimeChannel {
    readonly name: string;
    private readonly socket;
    readonly bindings: Binding[];
    private statusCallback?;
    private presence;
    private subscribed;
    private pendingAcks;
    private ackTimer;
    private seq;
    private readonly uid;
    constructor(name: string, socket: RealtimeClient);
    /** Row changes: `.on('change', { table: 'todos', event: 'INSERT' }, cb)`. `event` may be `*` or a list. */
    on<R extends object = Row>(type: 'change', filter: {
        table: string;
        event?: SubscribeEvent | '*' | SubscribeEvent[];
        filter?: string;
    }, callback: (change: Change<R>) => void): this;
    /** Broadcast messages on this channel: `.on('broadcast', { event: 'cursor' }, cb)`. Use `*` for all events. */
    on<P = unknown>(type: 'broadcast', filter: {
        event: string;
    }, callback: (message: BroadcastMessage<P>) => void): this;
    /** The members present on this channel, every time it changes. */
    on(type: 'presence', callback: (members: PresenceMember[]) => void): this;
    /** Start listening. The optional callback receives status updates. */
    subscribe(callback?: (status: ChannelStatus, err?: Error) => void): this;
    /** Send a broadcast message to everyone on this channel. */
    send(message: {
        event: string;
        payload?: unknown;
    }): 'ok' | 'queued';
    /** Share your presence state on this channel. Call again to update it. */
    track(state: Record<string, unknown>): 'ok' | 'queued';
    /** Stop sharing presence (stays joined for broadcasts). */
    untrack(): 'ok' | 'queued';
    /** Stop listening and leave the channel. */
    unsubscribe(): void;
    /** @internal Sends every subscription for this channel (on subscribe and after reconnects). */
    resubscribe(): void;
    /** @internal */
    teardown(): void;
    /** @internal */
    handle(msg: ServerMessage): void;
    /** @internal */
    owns(msg: ServerMessage): boolean;
    /** @internal */
    status(status: ChannelStatus, err?: Error): void;
    private sendSubscribe;
}
/** One WebSocket per client, shared by all channels. Reconnects with backoff. */
export declare class RealtimeClient {
    private readonly endpoint;
    private token;
    private readonly options;
    private readonly auth;
    private ws;
    private channels;
    private queue;
    private attempts;
    private reconnectTimer;
    private heartbeatTimer;
    private pongTimer;
    private stateListeners;
    private messageListeners;
    state: ConnectionState;
    private opening;
    constructor(endpoint: string, token: () => string, options?: NonNullable<ClientOptions['realtime']>, auth?: {
        /** Resolves once the token is fresh enough to connect with, or returns null when it already is. */
        ready?: () => Promise<unknown> | null;
        /** Called when the server closes the socket because its token expired. */
        expired?: () => Promise<unknown>;
    });
    /** Listen for connection state changes. Returns an unsubscribe function. */
    onConnectionChange(callback: (state: ConnectionState) => void): () => void;
    /** See every protocol message (for debugging and inspectors). Returns an unsubscribe function. */
    onMessage(callback: (message: unknown, direction: 'in' | 'out') => void): () => void;
    /** All channels that are subscribed. */
    getChannels(): RealtimeChannel[];
    /**
     * Without a token: reconnect with the current one (called automatically on
     * sign in and sign out). With a refreshed token for the same user: hand it
     * to the open socket, which then stays open past the old token's expiry.
     */
    setAuth(token?: string): void;
    /** @internal */
    attach(channel: RealtimeChannel): void;
    /** @internal */
    detach(channel: RealtimeChannel): void;
    /** Close the socket and stop reconnecting. Channels are kept and resubscribe on the next `connect()`. */
    disconnect(): void;
    /** Open the socket (subscribing a channel does this for you). */
    connect(): void;
    /** @internal */
    send(message: Record<string, unknown>): 'ok' | 'queued';
    private scheduleReconnect;
    private startHeartbeat;
    private clearTimers;
    private setState;
}
export declare class TidepoolClient {
    readonly url: string;
    readonly ref: string;
    readonly auth: AuthClient;
    readonly storage: StorageClient;
    readonly functions: FunctionsClient;
    readonly realtime: RealtimeClient;
    private readonly rest;
    private readonly api;
    private key;
    private userToken;
    constructor(url: string, ref: string, key: string, options?: ClientOptions);
    /** The token sent as `Authorization: Bearer`: the signed-in user's JWT, else the key. */
    private bearer;
    /** Replace the API key (for example, a refreshed dashboard token). */
    setKey(key: string): void;
    /** Query a table or view through the REST API. */
    from<R extends object = Row>(table: string): TableClient<R>;
    /**
     * Run one or more SQL statements through the management API. Needs a key
     * with the `sql` scope (a service key); never ship that key to browsers.
     * On failure, `error.statement_index` points at the failing statement and
     * `error.details.results` holds the results of the statements before it.
     */
    sql(query: string, params?: unknown[]): Promise<Result<SqlResult[]>>;
    /** Create (or reuse) a realtime channel. Call `.subscribe()` to start it. */
    channel(name: string): RealtimeChannel;
    /** Unsubscribe a channel. The socket closes when no channels are left. */
    removeChannel(channel: RealtimeChannel): void;
    /** Unsubscribe every channel and close the socket. */
    removeAllChannels(): void;
    /** All subscribed channels. */
    getChannels(): RealtimeChannel[];
}
/**
 * Create a client for one project.
 *
 * ```ts
 * const tp = createClient('https://tidepool.example.com', 'abcdefghijklmnopqrst', 'tp_anon_...')
 * ```
 */
export declare function createClient(url: string, ref: string, key: string, options?: ClientOptions): TidepoolClient;
export default createClient;
