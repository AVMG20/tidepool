import { usePage } from '@inertiajs/vue3';
import { parseJson } from '@tidepool/js';
import { computed } from 'vue';

export interface ApiError {
    code: string;
    message: string;
    status: number;
    statement_index?: number;
    /** The raw JSON body of the error response. */
    body?: unknown;
}

export type ApiResult<T> = { data: T; error: null; status: number } | { data: null; error: ApiError; status: number };

export interface RequestOptions {
    query?: Record<string, string | number | boolean | undefined | null>;
    headers?: Record<string, string>;
    signal?: AbortSignal;
}

function buildQuery(query?: RequestOptions['query']): string {
    if (!query) return '';
    const p = new URLSearchParams();
    for (const [k, v] of Object.entries(query)) if (v !== undefined && v !== null && v !== '') p.set(k, String(v));
    const s = p.toString();
    return s ? `?${s}` : '';
}

/**
 * Calls the management API (`/api/v1/...`) with the page's service JWT as a
 * Bearer token. Never throws: every call resolves to `{ data, error }`.
 */
export async function apiRequest<T>(
    method: string,
    url: string,
    token: string | undefined,
    body?: unknown,
    options: RequestOptions = {},
): Promise<ApiResult<T>> {
    const headers: Record<string, string> = { Accept: 'application/json', ...options.headers };
    if (token) headers.Authorization = `Bearer ${token}`;
    let payload: BodyInit | undefined;
    if (body !== undefined) {
        headers['Content-Type'] = 'application/json';
        payload = JSON.stringify(body);
    }

    let res: Response;
    try {
        res = await fetch(url + buildQuery(options.query), {
            method,
            headers,
            body: payload,
            signal: options.signal,
            credentials: 'same-origin',
        });
    } catch (err) {
        if (err instanceof DOMException && err.name === 'AbortError') {
            return { data: null, error: { code: 'aborted', message: 'Request cancelled', status: 0 }, status: 0 };
        }
        const message = err instanceof Error ? err.message : String(err);
        return { data: null, error: { code: 'network_error', message: `Network error: ${message}`, status: 0 }, status: 0 };
    }

    const text = res.status === 204 ? '' : await res.text();
    let json: unknown = null;
    if (text) {
        try {
            json = parseJson(text);
        } catch {
            json = text;
        }
    }

    if (!res.ok) {
        const e = (json && typeof json === 'object' && 'error' in json ? (json as { error: unknown }).error : null) as
            | { code?: string; message?: string; statement_index?: number }
            | string
            | null;
        const message =
            typeof e === 'string'
                ? e
                : (e?.message ?? (typeof json === 'string' && json ? json.slice(0, 300) : res.statusText || 'Request failed'));
        return {
            data: null,
            error: {
                code: typeof e === 'object' && e?.code ? e.code : `http_${res.status}`,
                message,
                status: res.status,
                statement_index: typeof e === 'object' && e ? e.statement_index : undefined,
                body: json,
            },
            status: res.status,
        };
    }

    return { data: json as T, error: null, status: res.status };
}

function client(base: () => string, token: () => string | undefined) {
    const call =
        (method: string) =>
        <T>(path: string, body?: unknown, options?: RequestOptions) =>
            apiRequest<T>(method, base() + path, token(), body, options);
    return {
        get: <T>(path: string, options?: RequestOptions) => apiRequest<T>('GET', base() + path, token(), undefined, options),
        post: call('POST'),
        put: call('PUT'),
        patch: call('PATCH'),
        del: <T = null>(path: string, options?: RequestOptions) =>
            apiRequest<T>('DELETE', base() + path, token(), undefined, options),
    };
}

/**
 * The management API for the current project: `api.get('/tables')` calls
 * `/api/v1/projects/{ref}/tables`.
 */
export function useApi() {
    const page = usePage<{ project?: { ref: string }; token?: string }>();
    const ref = computed(() => page.props.project?.ref ?? '');
    return client(
        () => `/api/v1/projects/${encodeURIComponent(ref.value)}`,
        () => page.props.token,
    );
}

/** The account-level management API (`/api/v1/...`), using the session cookie or the page token. */
export function useAccountApi() {
    const page = usePage<{ token?: string }>();
    return client(
        () => '/api/v1',
        () => page.props.token,
    );
}
