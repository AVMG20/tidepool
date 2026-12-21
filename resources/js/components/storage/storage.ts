import type { TransformOptions } from '@tidepool/js';

/** One file as listed by GET /api/v1/projects/{ref}/buckets/{name}/objects. */
export interface StoredObject {
    bucket?: string;
    name: string;
    size: number;
    content_type: string;
    etag?: string;
    updated_at: string;
}

export type ReadAccess = 'public' | 'authenticated' | 'owner' | 'service';
export type WriteAccess = 'owner' | 'authenticated' | 'service';

export interface BucketLimits {
    file_size_limit?: number | null;
    user_uploads_per_minute?: number | null;
    bucket_uploads_per_minute?: number | null;
    max_objects_per_user?: number | null;
    max_bytes_per_user?: number | null;
}

export interface BucketRecord extends BucketLimits {
    id?: number;
    name: string;
    public: boolean;
    read_access?: ReadAccess;
    write_access?: WriteAccess;
    allowed_mime_types?: string[] | null;
    created_at?: string;
}

export const READ_ACCESS: { value: ReadAccess; label: string; hint: string }[] = [
    { value: 'owner', label: 'Only their own folder', hint: 'Signed-in users read files under {user_id}/.' },
    { value: 'authenticated', label: 'Any signed-in user', hint: 'Every signed-in user reads every file.' },
    { value: 'public', label: 'Anyone with the URL', hint: 'No key needed; image renders too.' },
    { value: 'service', label: 'Service key only', hint: 'Only your server and the dashboard.' },
];

export const WRITE_ACCESS: { value: WriteAccess; label: string; hint: string }[] = [
    { value: 'owner', label: 'Only their own folder', hint: 'Signed-in users upload and delete under {user_id}/.' },
    { value: 'authenticated', label: 'Any signed-in user', hint: 'Every signed-in user writes anywhere.' },
    { value: 'service', label: 'Service key only', hint: 'Only your server and the dashboard.' },
];

/** Mirrors the defaults in objects/rules.go. */
export const LIMIT_DEFAULTS = {
    file_size_limit: 50 * 1024 * 1024,
    user_uploads_per_minute: 60,
    bucket_uploads_per_minute: 1000,
    max_objects_per_user: 1000,
    max_bytes_per_user: null,
} satisfies Record<keyof BucketLimits, number | null>;

export function readAccessOf(b: BucketRecord): ReadAccess {
    return b.read_access ?? (b.public ? 'public' : 'owner');
}

export interface FolderEntry {
    kind: 'folder';
    name: string;
    prefix: string;
    count: number;
    size: number;
}

export interface FileEntry {
    kind: 'file';
    name: string;
    object: StoredObject;
}

export type Entry = FolderEntry | FileEntry;

/** Renderable by the image transformer (objects/images.go). */
export const RENDERABLE = ['image/jpeg', 'image/png', 'image/gif', 'image/webp'];

export function isImage(o: Pick<StoredObject, 'content_type'>): boolean {
    return o.content_type.startsWith('image/');
}

export function isRenderable(o: Pick<StoredObject, 'content_type'>): boolean {
    return RENDERABLE.includes(o.content_type.split(';')[0]!.trim());
}

/** Groups a recursive listing into the folders and files directly under `prefix`. */
export function entriesAt(objects: StoredObject[], prefix: string): Entry[] {
    const folders = new Map<string, FolderEntry>();
    const files: FileEntry[] = [];
    for (const o of objects) {
        if (!o.name.startsWith(prefix)) continue;
        const rest = o.name.slice(prefix.length);
        const slash = rest.indexOf('/');
        if (slash === -1) {
            if (rest !== '.keep') files.push({ kind: 'file', name: rest, object: o });
            continue;
        }
        const name = rest.slice(0, slash);
        const f = folders.get(name) ?? { kind: 'folder', name, prefix: `${prefix}${name}/`, count: 0, size: 0 };
        f.count++;
        f.size += o.size;
        folders.set(name, f);
    }
    return [
        ...[...folders.values()].sort((a, b) => a.name.localeCompare(b.name)),
        ...files.sort((a, b) => a.name.localeCompare(b.name)),
    ];
}

function encodePath(path: string): string {
    return path.split('/').filter(Boolean).map(encodeURIComponent).join('/');
}

export function transformQuery(t?: TransformOptions): string {
    if (!t) return '';
    const p = new URLSearchParams();
    for (const key of ['width', 'height', 'format', 'quality', 'fit'] as const) {
        const v = t[key];
        if (v !== undefined && v !== null && String(v) !== '') p.set(key, String(v));
    }
    return p.toString();
}

/**
 * The URL of an object (or a render of it) under `base` (an origin). Private
 * buckets get `apikey=` so an <img> can load them without headers.
 */
export function objectUrl(
    base: string,
    ref: string,
    bucket: string,
    path: string,
    options: { transform?: TransformOptions; apikey?: string; version?: string } = {},
): string {
    const kind = options.transform ? 'render' : 'object';
    const url = `${base}/storage/v1/${encodeURIComponent(ref)}/${kind}/${encodeURIComponent(bucket)}/${encodePath(path)}`;
    const params = new URLSearchParams(transformQuery(options.transform));
    if (options.version) params.set('v', options.version);
    if (options.apikey) params.set('apikey', options.apikey);
    const q = params.toString();
    return q ? `${url}?${q}` : url;
}
