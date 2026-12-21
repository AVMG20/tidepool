import { ref, watch } from 'vue';

export interface HistoryEntry {
    id: string;
    sql: string;
    at: string;
    durationMs: number;
    ok: boolean;
    statements: number;
    /** Statements that ran before a failure (only set when ok is false). */
    succeeded?: number;
    rows?: number;
    error?: string;
}

const LIMIT = 50;

function read<T>(key: string, fallback: T): T {
    try {
        const raw = localStorage.getItem(key);
        return raw ? (JSON.parse(raw) as T) : fallback;
    } catch {
        return fallback;
    }
}

function write(key: string, value: unknown) {
    try {
        localStorage.setItem(key, JSON.stringify(value));
    } catch {
        // Storage full or blocked: history is a convenience, so ignore.
    }
}

/** A value mirrored to localStorage under `key`. */
export function useStored<T>(key: string, fallback: T) {
    const value = ref(read<T>(key, fallback));
    watch(value, (v) => write(key, v), { deep: true });
    return value;
}

/** The last 50 SQL runs of a project, kept in this browser only. */
export function useSqlHistory(ref: string) {
    const entries = useStored<HistoryEntry[]>(`tidepool.sql.history.${ref}`, []);
    return {
        entries,
        add(entry: Omit<HistoryEntry, 'id' | 'at'>) {
            entries.value = [
                { ...entry, id: Math.random().toString(36).slice(2), at: new Date().toISOString() },
                ...entries.value,
            ].slice(0, LIMIT);
        },
        clear() {
            entries.value = [];
        },
    };
}
