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

export interface BucketRecord {
    id?: number;
    name: string;
    public: boolean;
    file_size_limit?: number | null;
    allowed_mime_types?: string[] | null;
    created_at?: string;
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
