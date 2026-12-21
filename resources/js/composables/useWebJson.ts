/**
 * JSON calls to routes in the web group (session + CSRF), such as /admin/*.
 * Sends the XSRF-TOKEN cookie back as X-XSRF-TOKEN, the way Inertia and Axios
 * do. Never throws: every call resolves to `{ data, error }`.
 */

export interface WebError {
    message: string;
    status: number;
    /** Laravel validation errors per field (422). */
    errors: Record<string, string>;
}

export type WebResult<T> = { data: T; error: null; status: number } | { data: null; error: WebError; status: number };

function xsrfToken(): string | null {
    const match = document.cookie.match(/(?:^|;\s*)XSRF-TOKEN=([^;]*)/);
    return match ? decodeURIComponent(match[1]!) : null;
}

function firstMessage(v: unknown): string | undefined {
    if (typeof v === 'string') return v;
    if (Array.isArray(v) && typeof v[0] === 'string') return v[0];
    return undefined;
}

export async function webJson<T>(method: string, url: string, body?: unknown): Promise<WebResult<T>> {
    const headers: Record<string, string> = {
        Accept: 'application/json',
        'X-Requested-With': 'XMLHttpRequest',
    };
    const token = xsrfToken();
    if (token) headers['X-XSRF-TOKEN'] = token;
    if (body !== undefined) headers['Content-Type'] = 'application/json';

    let res: Response;
    try {
        res = await fetch(url, {
            method,
            headers,
            body: body === undefined ? undefined : JSON.stringify(body),
            credentials: 'same-origin',
        });
    } catch (err) {
        const message = err instanceof Error ? err.message : String(err);
        return { data: null, error: { message: `Network error: ${message}`, status: 0, errors: {} }, status: 0 };
    }

    const text = res.status === 204 ? '' : await res.text().catch(() => '');
    let json: unknown = null;
    if (text) {
        try {
            json = JSON.parse(text);
        } catch {
            json = text;
        }
    }

    if (!res.ok) {
        const obj = json && typeof json === 'object' ? (json as Record<string, unknown>) : {};
        const errors: Record<string, string> = {};
        if (obj.errors && typeof obj.errors === 'object') {
            for (const [field, v] of Object.entries(obj.errors as Record<string, unknown>)) {
                const m = firstMessage(v);
                if (m) errors[field] = m;
            }
        }
        const nested = obj.error && typeof obj.error === 'object' ? (obj.error as { message?: unknown }).message : obj.error;
        const message =
            firstMessage(obj.message) ??
            firstMessage(nested) ??
            Object.values(errors)[0] ??
            (res.status === 419 ? 'Your session expired. Refresh the page and try again.' : undefined) ??
            (typeof json === 'string' && json ? json.slice(0, 300) : res.statusText || 'Request failed');
        return { data: null, error: { message, status: res.status, errors }, status: res.status };
    }

    return { data: json as T, error: null, status: res.status };
}

export function useWebJson() {
    return {
        get: <T>(url: string) => webJson<T>('GET', url),
        post: <T>(url: string, body?: unknown) => webJson<T>('POST', url, body),
        put: <T>(url: string, body?: unknown) => webJson<T>('PUT', url, body),
        patch: <T>(url: string, body?: unknown) => webJson<T>('PATCH', url, body),
        del: <T = null>(url: string) => webJson<T>('DELETE', url),
    };
}
