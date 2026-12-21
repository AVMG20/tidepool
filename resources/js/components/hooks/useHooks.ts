import { usePage } from '@inertiajs/vue3';
import { computed, reactive } from 'vue';
import { toast } from 'vue-sonner';
import { apiRequest } from '@/composables/useApi';
import { HOOK_EVENTS, type FunctionHook, type HookEvent, type ProjectProps, type TidepoolFunction } from '@/types';

/** One function attached to one event, as seen from a table. */
export interface Attachment {
    fn: TidepoolFunction;
    event: HookEvent;
    /** The hook's table: the table itself or "*" for every table. */
    table: string;
}

interface Store {
    functions: TidepoolFunction[] | null;
    loading: boolean;
    error: string | null;
    promise: Promise<void> | null;
}

// One store per project, shared by every component on the page.
const stores = new Map<string, Store>();

function storeFor(ref: string): Store {
    let s = stores.get(ref);
    if (!s) {
        s = reactive<Store>({ functions: null, loading: false, error: null, promise: null });
        stores.set(ref, s);
    }
    return s;
}

/** Hooks of a project's functions, grouped by table and event. Loads GET /functions once per page. */
export function useHooks() {
    const page = usePage<ProjectProps>();
    const ref = page.props.project.ref;
    const token = () => page.props.token;
    const store = storeFor(ref);
    const base = `/api/v1/projects/${encodeURIComponent(ref)}`;

    async function refresh(): Promise<void> {
        store.loading = true;
        const res = await apiRequest<TidepoolFunction[]>('GET', `${base}/functions`, token());
        store.loading = false;
        if (res.error) {
            store.error = res.error.message;
            store.functions ??= [];
            return;
        }
        store.error = null;
        store.functions = res.data ?? [];
    }

    function ensureLoaded(): Promise<void> {
        if (store.functions) return Promise.resolve();
        store.promise ??= refresh().finally(() => (store.promise = null));
        return store.promise;
    }

    const functions = computed(() => store.functions ?? []);

    /** Every attachment that applies to a table (its own hooks plus "*" hooks), by event. */
    function forTable(table: string): Record<HookEvent, Attachment[]> {
        const out = Object.fromEntries(HOOK_EVENTS.map((e) => [e, [] as Attachment[]])) as Record<HookEvent, Attachment[]>;
        for (const fn of functions.value) {
            for (const h of fn.hooks ?? []) {
                if ((h.table === table || h.table === '*') && h.event in out) {
                    out[h.event as HookEvent].push({ fn, event: h.event as HookEvent, table: h.table });
                }
            }
        }
        return out;
    }

    /** How many hooks run for a table (including "*" hooks). */
    function countFor(table: string): number {
        let n = 0;
        for (const fn of functions.value) for (const h of fn.hooks ?? []) if (h.table === table || h.table === '*') n++;
        return n;
    }

    /** Hooks grouped by their own table name ("*" included as its own key). */
    const byTable = computed(() => {
        const map = new Map<string, Attachment[]>();
        for (const fn of functions.value) {
            for (const h of fn.hooks ?? []) {
                const list = map.get(h.table) ?? [];
                list.push({ fn, event: h.event as HookEvent, table: h.table });
                map.set(h.table, list);
            }
        }
        return map;
    });

    function replace(fn: TidepoolFunction) {
        if (!store.functions) return;
        const i = store.functions.findIndex((f) => f.id === fn.id);
        if (i >= 0) store.functions.splice(i, 1, fn);
        else store.functions.push(fn);
    }

    async function patch(fn: TidepoolFunction, body: Record<string, unknown>, success: string): Promise<boolean> {
        const res = await apiRequest<TidepoolFunction>(
            'PATCH',
            `${base}/functions/${encodeURIComponent(fn.slug)}`,
            token(),
            body,
        );
        if (res.error) {
            toast.error(`Could not update ${fn.slug}`, { description: res.error.message });
            return false;
        }
        replace(res.data);
        if (res.data.build_error && !fn.build_error) {
            toast.warning(`${fn.slug} saved with a build error`, { description: res.data.build_error });
        } else {
            toast.success(success);
        }
        return true;
    }

    function setEnabled(fn: TidepoolFunction, enabled: boolean) {
        return patch(fn, { enabled }, `${fn.slug} ${enabled ? 'enabled' : 'disabled'}`);
    }

    function attach(fn: TidepoolFunction, table: string, event: HookEvent) {
        const hooks: FunctionHook[] = [...(fn.hooks ?? [])];
        if (!hooks.some((h) => h.table === table && h.event === event)) hooks.push({ table, event });
        return patch(fn, { hooks }, `${fn.slug} now runs ${event.replace('_', ' ')} on ${table === '*' ? 'every table' : table}`);
    }

    function detach(fn: TidepoolFunction, table: string, event: HookEvent) {
        const hooks = (fn.hooks ?? []).filter((h) => !(h.table === table && h.event === event));
        return patch(fn, { hooks }, `Removed ${fn.slug} from ${table === '*' ? 'every table' : table} ${event.replace('_', ' ')}`);
    }

    async function create(body: {
        slug: string;
        description: string;
        source: string;
        hooks: FunctionHook[];
    }): Promise<{ fn: TidepoolFunction | null; error: string | null }> {
        const res = await apiRequest<TidepoolFunction>('POST', `${base}/functions`, token(), {
            ...body,
            http: false,
            public: false,
            enabled: true,
        });
        if (res.error) return { fn: null, error: res.error.message };
        replace(res.data);
        return { fn: res.data, error: null };
    }

    return {
        functions,
        loaded: computed(() => store.functions !== null),
        loading: computed(() => store.loading),
        error: computed(() => store.error),
        ensureLoaded,
        refresh,
        forTable,
        countFor,
        byTable,
        setEnabled,
        attach,
        detach,
        create,
        editUrl: (slug: string) => `/project/${ref}/functions/${encodeURIComponent(slug)}`,
        hooksUrl: (table: string) => `/project/${ref}/editor/${encodeURIComponent(table)}?view=hooks`,
    };
}
