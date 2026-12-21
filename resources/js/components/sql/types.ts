import type { SqlResult } from '@/types';

export interface RunError {
    code: string;
    message: string;
    /** 0-based index of the failing statement, when the server reported one. */
    statementIndex?: number;
    statement?: string;
}

export interface RunState {
    results: SqlResult[];
    error: RunError | null;
    totalMs: number;
    ranAt: string;
}
