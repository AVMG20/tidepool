import type { Index, Table } from '@/types';

export interface Relation {
    from: string;
    column: string;
    to: string;
    toColumn: string;
    onDelete: string;
}

export function relations(tables: Table[]): Relation[] {
    return tables.flatMap((t) =>
        t.columns
            .filter((c) => c.references)
            .map((c) => ({
                from: t.name,
                column: c.name,
                to: c.references!.table,
                toColumn: c.references!.column || 'id',
                onDelete: c.references!.on_delete && c.references!.on_delete !== 'NO ACTION' ? c.references!.on_delete : '',
            })),
    );
}

export function originLabel(ix: Index): string {
    if (ix.origin === 'pk') return 'primary key';
    if (ix.origin === 'u') return 'unique constraint';
    return ix.unique ? 'unique index' : 'index';
}

/** Only indexes made with CREATE INDEX can be dropped; constraint indexes belong to the table definition. */
export function droppable(ix: Index): boolean {
    return ix.origin === 'c';
}
