import type { BroadcastMessage, Change, PresenceMember } from '@tidepool/js';

export type StreamEntry =
    | { id: number; at: Date; kind: 'change'; change: Change }
    | { id: number; at: Date; kind: 'broadcast'; direction: 'in' | 'out'; message: BroadcastMessage }
    | { id: number; at: Date; kind: 'presence'; channel: string; members: PresenceMember[] }
    | { id: number; at: Date; kind: 'system'; level: 'info' | 'error'; text: string };

/** Keys whose values differ between the old and the new record of an UPDATE. */
export function changedKeys(change: Change): string[] {
    const a = change.old_record ?? {};
    const b = change.record ?? {};
    const keys = new Set([...Object.keys(a), ...Object.keys(b)]);
    return [...keys].filter((k) => JSON.stringify(a[k]) !== JSON.stringify(b[k]));
}

export const TYPE_TONE: Record<string, string> = {
    INSERT: 'border-brand/30 bg-brand/10 text-brand-text',
    UPDATE: 'border-info/30 bg-info/10 text-info',
    DELETE: 'border-destructive/30 bg-destructive/10 text-destructive',
    SCHEMA: 'border-warning/30 bg-warning/10 text-warning',
    BROADCAST: 'border-[#bf9bff]/30 bg-[#bf9bff]/10 text-[#bf9bff]',
    PRESENCE: 'border-[#5eead4]/30 bg-[#5eead4]/10 text-[#5eead4]',
    INFO: 'border-border-strong bg-secondary text-muted-foreground',
    ERROR: 'border-destructive/30 bg-destructive/10 text-destructive',
};

type DistributiveOmit<T, K extends PropertyKey> = T extends unknown ? Omit<T, K> : never;

/** A stream entry before it gets its id and timestamp. */
export type NewStreamEntry = DistributiveOmit<StreamEntry, 'id' | 'at'>;
