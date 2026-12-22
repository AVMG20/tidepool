/** Shapes shared between the Go backend (tursodb, models) and the pages. */

export type Kind =
    | 'text'
    | 'integer'
    | 'real'
    | 'numeric'
    | 'boolean'
    | 'json'
    | 'datetime'
    | 'date'
    | 'uuid'
    | 'blob'
    | 'vector';

export const KINDS: Kind[] = [
    'text',
    'integer',
    'real',
    'numeric',
    'boolean',
    'json',
    'datetime',
    'date',
    'uuid',
    'blob',
    'vector',
];

export interface Reference {
    table: string;
    column: string;
    on_delete?: string;
}

export interface Column {
    name: string;
    type: string;
    kind: Kind;
    dimensions?: number;
    not_null: boolean;
    default: string | null;
    primary_key: boolean;
    unique: boolean;
    references: Reference | null;
    /** Never returned to anon keys or end-user JWTs; only the service role, the dashboard and hooks see it. */
    hidden?: boolean;
    /** Clients can't set it; only hooks and the service role can. */
    read_only?: boolean;
    /** The end user a row belongs to: set on client inserts; clients only see and change their own rows. */
    owner?: boolean;
    /** Laravel-style validation rules, e.g. ["required", "max:255", "email"]. */
    rules?: string[] | null;
    /** Timestamp columns the server sets itself: on insert ("created") or on every write ("updated"). */
    auto?: 'created' | 'updated' | null;
    /** Kept in sync by Tidepool Auth (the users table's id, email and sign-in times): nobody can set, rename, retype or drop it. */
    system?: boolean;
    /** Of a system table: its value is masked, and can't be filtered or sorted on. */
    secret?: boolean;
}

export interface Index {
    name: string;
    unique: boolean;
    columns: string[];
    /** c = CREATE INDEX, u = UNIQUE constraint, pk = primary key */
    origin: 'c' | 'u' | 'pk' | string;
}

export interface Table {
    name: string;
    type: 'table' | 'view' | string;
    columns: Column[];
    indexes: Index[] | null;
    row_count: number;
    sql: string;
    /** One of Tidepool's own tables (_tp_sessions, ...): read-only. */
    system?: boolean;
    /** What a system table holds. */
    about?: string;
}

export interface ColumnDef {
    name: string;
    type: Kind;
    dimensions?: number;
    not_null?: boolean;
    default?: string | null;
    primary_key?: boolean;
    unique?: boolean;
    references?: Reference | null;
    hidden?: boolean;
    read_only?: boolean;
    owner?: boolean;
    /** Laravel-style validation rules, e.g. ["required", "max:255", "email"]. */
    rules?: string[] | null;
}

export interface TableDef {
    name: string;
    columns: ColumnDef[];
    timestamps: boolean;
    /** Type of the `id` added when no column is the primary key. */
    id_type?: 'integer' | 'uuid';
}

export interface SqlResult {
    statement: string;
    columns: string[] | null;
    rows: unknown[][] | null;
    rows_affected: number;
    last_insert_id: number;
    duration_ms: number;
}

export interface Change {
    project: string;
    table: string;
    type: 'INSERT' | 'UPDATE' | 'DELETE' | 'SCHEMA';
    record: Record<string, unknown> | null;
    old_record: Record<string, unknown> | null;
    count: number;
    source: string;
    commit_timestamp: string;
}

export interface Usage {
    /** Database files plus stored objects across the user's projects. */
    bytes: number;
    quota_bytes: number;
    projects: number;
    max_projects: number;
}

export interface User {
    id: number;
    name: string;
    email: string;
    is_admin?: boolean;
    usage?: Usage | null;
}

export type RegistrationMode = 'open' | 'invite' | 'closed';

/** The install's automatic backup schedule. */
export interface BackupSettings {
    enabled: boolean;
    /** Daily backups kept per project. */
    retention: number;
}

/** A stored snapshot of a project database. */
export interface Backup {
    id: string;
    kind: 'auto' | 'manual' | 'pre_restore';
    created_at: string;
    size_bytes: number;
}

/** A row on the admin page (effective limits, defaults filled in). */
export interface AdminUser {
    id: number;
    name: string;
    email: string;
    is_admin: boolean;
    projects: number;
    usage_bytes: number;
    quota_bytes: number;
    max_projects: number;
    created_at: string;
}

export interface Invite {
    id: number;
    token: string;
    /** The full /register?invite= link. */
    url: string;
    email: string | null;
    uses: number;
    max_uses: number | null;
    expires_at: string | null;
    created_at: string;
}

export interface ProjectSummary {
    ref: string;
    name: string;
}

export interface Project {
    ref: string;
    name: string;
    created_at: string;
    api_url: string;
    anon_key: string;
    features: ProjectFeature[];
}

/** An optional dashboard section; shown when enabled or already in use. */
export interface ProjectFeature {
    key: string;
    description: string;
    enabled: boolean;
    in_use: boolean;
    visible: boolean;
}

export interface ProjectStats {
    tables: number;
    rows: number;
    size_bytes: number;
    functions: number;
    webhooks: number;
    buckets: number;
    users: number;
}

export type OAuthProviderName = 'github' | 'google' | 'discord' | 'custom';

/** One of a project's ways to sign in, picked by its slug. */
export interface OAuthProvider {
    id: number;
    provider: OAuthProviderName;
    slug: string;
    name: string;
    client_id: string;
    scopes: string[] | null;
    issuer: string | null;
    authorize_url: string | null;
    token_url: string | null;
    userinfo_url: string | null;
    enabled: boolean;
    /** Whether a verified email from this provider may sign in to an existing passwordless account with that email. */
    trust_email: boolean;
    created_at: string;
    updated_at: string;
}

/** A provider of another project, which can be copied to this one. */
export interface OAuthProviderElsewhere {
    project: string;
    slug: string;
    name: string;
}

export interface AuthRedirects {
    redirect_urls: string[];
    allow_localhost: boolean;
}

export interface Token {
    id: number;
    user_id: number;
    project_id: number | null;
    kind: 'account' | 'project';
    role: 'anon' | 'service' | string;
    name: string;
    prefix: string;
    plaintext?: string | null;
    scopes: string[] | null;
    last_used_at: string | null;
    expires_at: string | null;
    created_at: string;
    updated_at: string;
}

export interface SavedQuery {
    id: number;
    project_id: number;
    name: string;
    sql: string;
    created_at: string;
    updated_at: string;
}

/**
 * Hook events. before_select scopes the reads of clients (anon key and end users) with w.Where / w.Or,
 * or denies them. Writes run in three phases per operation:
 * - before_*: in the write's transaction, before the row is written (validate, enrich w.New, Reject).
 * - after_*: in the same transaction, after the row is written (sees the new id; atomic writes to
 *   other tables; Reject rolls everything back).
 * - on_*: asynchronously after commit (emails, HTTP calls); best-effort, cannot reject.
 */
export type HookEvent =
    | 'before_select'
    | 'before_insert'
    | 'before_update'
    | 'before_delete'
    | 'after_insert'
    | 'after_update'
    | 'after_delete'
    | 'on_insert'
    | 'on_update'
    | 'on_delete';

export const HOOK_EVENTS: HookEvent[] = [
    'before_select',
    'before_insert',
    'before_update',
    'before_delete',
    'after_insert',
    'after_update',
    'after_delete',
    'on_insert',
    'on_update',
    'on_delete',
];

export interface FunctionHook {
    table: string;
    event: HookEvent | string;
}

export interface TidepoolFunction {
    id: number;
    project_id: number;
    slug: string;
    description: string;
    source: string;
    /** Go source of the function's tests, "" without any. */
    tests: string;
    http: boolean;
    public: boolean;
    hooks: FunctionHook[] | null;
    schedules: string[] | null;
    enabled: boolean;
    version: number;
    build_error: string | null;
    created_at: string;
    updated_at: string;
}

/** The outcome of a function's tests; error is set when they don't build. */
export interface TestReport {
    function: string;
    ok: boolean;
    passed: number;
    failed: number;
    error?: string;
    tests: TestCase[];
    duration_ms: number;
}

export interface TestCase {
    name: string;
    ok: boolean;
    failures: { line?: number; message: string }[];
    logs: string[];
    duration_ms: number;
}

export interface FunctionLog {
    id: number;
    project_id: number;
    function_id: number;
    trigger: string;
    level: string;
    message: string;
    status: number;
    duration_ms: number;
    created_at: string;
}

export type JobStatus = 'pending' | 'running' | 'failed';

/** A queued run of a function's Job. Successful jobs are deleted. */
export interface FunctionJob {
    id: number;
    function_id: number;
    function: string;
    schedule: string;
    payload: unknown;
    status: JobStatus;
    attempts: number;
    max_attempts: number;
    run_at: string;
    started_at: string | null;
    last_error: string | null;
    created_at: string;
}

export interface FunctionSchedule {
    function: string;
    schedule: string;
    enabled: boolean;
    next_run: string | null;
}

export type ActivitySource = 'api' | 'function' | 'job' | 'webhook';

/** One line of the project's activity log. */
export interface ActivityEntry {
    id: string;
    source: ActivitySource;
    level: 'ok' | 'error';
    title: string;
    detail: string;
    status: number;
    duration_ms: number;
    function?: string;
    trigger?: string;
    at: string;
    link?: string;
}

export interface ActivityCounts {
    ok: number;
    error: number;
}

/** Activity counts for the last 24 hours, plus the current job queue. */
export interface ActivityTotals {
    api: ActivityCounts;
    function: ActivityCounts;
    job: ActivityCounts;
    webhook: ActivityCounts;
    pending_jobs: number;
    failed_jobs: number;
}

export interface Secret {
    name: string;
    created_at: string;
}

export interface Webhook {
    id: number;
    project_id: number;
    name: string;
    url: string;
    table: string;
    events: string[] | null;
    headers: Record<string, string> | null;
    enabled: boolean;
    created_at: string;
    updated_at: string;
    /** Only returned once, when the webhook is created. */
    secret?: string;
}

export interface WebhookDelivery {
    id: number;
    webhook_id: number;
    project_id: number;
    event: string;
    payload: string;
    status_code: number | null;
    response: string | null;
    error: string | null;
    attempt: number;
    duration_ms?: number;
    created_at: string;
}

export interface Bucket {
    name: string;
    public: boolean;
    created_at?: string;
    objects?: number;
    size_bytes?: number;
}

export interface StorageObject {
    name: string;
    path?: string;
    size?: number;
    content_type?: string;
    updated_at?: string;
    created_at?: string;
}

export interface LinkedIdentity {
    provider: string;
    email: string;
    created_at: string;
    last_sign_in_at: string | null;
}

/** An end user: the auth fields plus their row in the users table (custom columns are merged in). */
export interface EndUser {
    id: string | number;
    email: string;
    data?: Record<string, unknown> | null;
    created_at?: string;
    last_sign_in_at?: string | null;
    email_confirmed_at?: string | null;
    has_password?: boolean;
    identities?: LinkedIdentity[];
    [column: string]: unknown;
}

/** Props every page receives from the Inertia share function. */
export interface SharedProps {
    name: string;
    auth: { user: User | null };
    flash?: { status?: string; token?: string } | null;
    status?: string | null;
    errors?: Record<string, string>;
    [key: string]: unknown;
}

/** Props every /project/{ref} page receives from dashboard.Render. */
export interface ProjectProps extends SharedProps {
    project: Project;
    projects: ProjectSummary[];
    token: string;
}
