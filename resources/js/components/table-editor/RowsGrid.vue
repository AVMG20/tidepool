<script setup lang="ts">
import {
    ArrowDown,
    ArrowUp,
    ChevronDown,
    Eye,
    EyeOff,
    Fingerprint,
    KeyRound,
    Link2,
    Loader2,
    Lock,
    ShieldCheck,
    Clock,
    LockKeyhole,
    LockOpen,
    Maximize2,
    Pencil,
    Plus,
    TextCursorInput,
    Trash2,
    UserRound,
} from '@lucide/vue';
import { computed, nextTick, ref } from 'vue';
import CodeEditor from '@/components/CodeEditor.vue';
import TypeBadge from '@/components/TypeBadge.vue';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Popover, PopoverAnchor, PopoverContent } from '@/components/ui/popover';
import { Skeleton } from '@/components/ui/skeleton';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { cn } from '@/lib/utils';
import type { Column } from '@/types';
import { display, needsPopover, parseInput, toInput, type RowData, type SortRule } from './editor';

const props = defineProps<{
    columns: Column[];
    rows: RowData[];
    rowKey: (row: RowData, index: number) => string;
    loading: boolean;
    editable: boolean;
    /** Whether rows can be selected. */
    selectable: boolean;
    schemaEditable: boolean;
    sort: SortRule[];
    offset: number;
}>();
const selected = defineModel<Set<string>>('selected', { required: true });
const emit = defineEmits<{
    save: [row: RowData, column: Column, value: unknown, done: (ok: boolean, error?: string) => void];
    openRow: [row: RowData];
    sortBy: [column: string, ascending: boolean];
    editColumn: [column: Column];
    renameColumn: [column: Column];
    dropColumn: [column: Column];
    addColumn: [];
    toggleAccess: [column: Column, flag: 'hidden' | 'read_only', value: boolean];
}>();

const active = ref<{ r: number; c: number } | null>(null);
const editing = ref<{ r: number; c: number; text: string; error: string | null } | null>(null);
const popoverAnchor = ref<HTMLElement | null>(null);
const saving = ref(false);
const grid = ref<HTMLElement>();

const width = (c: Column) => {
    switch (c.kind) {
        case 'boolean':
            return 'w-[110px] min-w-[110px]';
        case 'integer':
        case 'real':
        case 'numeric':
            return 'w-[130px] min-w-[130px]';
        case 'uuid':
            return 'w-[300px] min-w-[300px]';
        case 'datetime':
            return 'w-[230px] min-w-[230px]';
        case 'json':
        case 'vector':
            return 'w-[260px] min-w-[260px]';
        default:
            return 'w-[220px] min-w-[220px]';
    }
};

const allSelected = computed(
    () => props.rows.length > 0 && props.rows.every((r, i) => selected.value.has(props.rowKey(r, i))),
);
const someSelected = computed(() => !allSelected.value && props.rows.some((r, i) => selected.value.has(props.rowKey(r, i))));

function toggleAll(on: boolean | 'indeterminate') {
    const next = new Set(selected.value);
    props.rows.forEach((r, i) => (on === true ? next.add(props.rowKey(r, i)) : next.delete(props.rowKey(r, i))));
    selected.value = next;
}

function toggle(key: string, on: boolean | 'indeterminate') {
    const next = new Set(selected.value);
    if (on === true) next.add(key);
    else next.delete(key);
    selected.value = next;
}

function sortDir(name: string) {
    const s = props.sort.find((x) => x.column === name);
    return s ? (s.ascending ? 'asc' : 'desc') : null;
}

function cellEl(r: number, c: number) {
    return grid.value?.querySelector<HTMLElement>(`[data-cell="${r}:${c}"]`) ?? null;
}

function focusCell(r: number, c: number) {
    if (r < 0 || c < 0 || r >= props.rows.length || c >= props.columns.length) return;
    active.value = { r, c };
    nextTick(() => {
        const el = cellEl(r, c);
        el?.focus({ preventScroll: false });
        el?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
    });
}

function startEdit(r: number, c: number, initial?: string) {
    const col = props.columns[c];
    const row = props.rows[r];
    if (!props.editable || !col || !row || col.auto || col.system) return;
    if (col.kind === 'boolean') return toggleBool(r, c);
    if (col.kind === 'blob') return;
    active.value = { r, c };
    editing.value = { r, c, text: initial ?? toInput(col.kind, row[col.name]), error: null };
    if (needsPopover(col.kind)) {
        popoverAnchor.value = cellEl(r, c);
    } else {
        nextTick(() => {
            const input = grid.value?.querySelector<HTMLInputElement>('[data-cell-input]');
            input?.focus();
            if (initial === undefined) input?.select();
        });
    }
}

function cancelEdit() {
    const e = editing.value;
    editing.value = null;
    popoverAnchor.value = null;
    if (e) focusCell(e.r, e.c);
}

function commit(value?: unknown, opts: { move?: number } = {}) {
    const e = editing.value;
    if (!e || saving.value) return;
    const col = props.columns[e.c]!;
    const row = props.rows[e.r]!;
    let v = value;
    if (v === undefined) {
        if (e.text === toInput(col.kind, row[col.name])) {
            editing.value = null;
            popoverAnchor.value = null;
            if (opts.move) focusCell(e.r + opts.move, e.c);
            else focusCell(e.r, e.c);
            return;
        }
        try {
            v = e.text === '' && col.kind !== 'text' ? null : parseInput(col.kind, e.text);
        } catch (err) {
            e.error = (err as Error).message;
            return;
        }
    }
    saving.value = true;
    emit('save', row, col, v, (ok, error) => {
        saving.value = false;
        if (!ok) {
            if (error && editing.value === e) e.error = error;
            return;
        }
        editing.value = null;
        popoverAnchor.value = null;
        focusCell(e.r + (opts.move ?? 0), e.c);
    });
}

function toggleBool(r: number, c: number) {
    const col = props.columns[c]!;
    const row = props.rows[r]!;
    if (!props.editable || col.system) return;
    emit('save', row, col, !row[col.name], () => undefined);
}

function setNull(r: number, c: number) {
    const col = props.columns[c]!;
    const row = props.rows[r]!;
    if (!props.editable || col.auto || col.system || col.not_null || row[col.name] === null) return;
    emit('save', row, col, null, () => undefined);
}

function onKeydown(e: KeyboardEvent) {
    if (editing.value || !active.value) return;
    const { r, c } = active.value;
    const moves: Record<string, [number, number]> = {
        ArrowUp: [-1, 0],
        ArrowDown: [1, 0],
        ArrowLeft: [0, -1],
        ArrowRight: [0, 1],
    };
    const m = moves[e.key];
    if (m) {
        e.preventDefault();
        focusCell(r + m[0], c + m[1]);
    } else if (e.key === 'Enter' || e.key === 'F2') {
        e.preventDefault();
        startEdit(r, c);
    } else if (e.key === ' ' && props.columns[c]?.kind === 'boolean') {
        e.preventDefault();
        toggleBool(r, c);
    } else if ((e.key === 'Delete' || e.key === 'Backspace') && props.editable) {
        e.preventDefault();
        setNull(r, c);
    } else if (e.key === 'Tab') {
        const next = c + (e.shiftKey ? -1 : 1);
        if (next >= 0 && next < props.columns.length) {
            e.preventDefault();
            focusCell(r, next);
        }
    } else if (e.key.length === 1 && !e.metaKey && !e.ctrlKey && !e.altKey && props.editable) {
        const col = props.columns[c];
        if (col && !needsPopover(col.kind) && col.kind !== 'boolean') {
            e.preventDefault();
            startEdit(r, c, e.key);
        }
    }
}

function onInputKeydown(e: KeyboardEvent) {
    if (e.key === 'Enter') {
        e.preventDefault();
        commit(undefined, { move: e.shiftKey ? -1 : 1 });
    } else if (e.key === 'Escape') {
        e.preventDefault();
        cancelEdit();
    } else if (e.key === 'Tab') {
        e.preventDefault();
        const ed = editing.value;
        commit();
        if (ed) focusCell(ed.r, ed.c + (e.shiftKey ? -1 : 1));
    }
}

const popoverOpen = computed({
    get: () => !!editing.value && !!popoverAnchor.value,
    set: (v) => {
        if (!v) cancelEdit();
    },
});
const popoverColumn = computed(() => (editing.value ? props.columns[editing.value.c] : undefined));

function formatJson() {
    if (!editing.value) return;
    try {
        editing.value.text = JSON.stringify(JSON.parse(editing.value.text), null, popoverColumn.value?.kind === 'vector' ? 0 : 2);
        editing.value.error = null;
    } catch (e) {
        editing.value.error = `Invalid JSON: ${(e as Error).message}`;
    }
}

const skeletonRows = Array.from({ length: 12 }, (_, i) => i);
</script>

<template>
    <div ref="grid" class="relative min-h-0 flex-1 overflow-auto" role="grid" :aria-rowcount="rows.length" @keydown="onKeydown">
        <table class="w-max min-w-full border-separate border-spacing-0 text-[13px]">
            <thead class="sticky top-0 z-20">
                <tr>
                    <th class="sticky left-0 z-30 w-[68px] min-w-[68px] border-r border-b bg-surface px-2">
                        <div class="flex items-center gap-2">
                            <Checkbox
                                :model-value="allSelected ? true : someSelected ? 'indeterminate' : false"
                                :disabled="!rows.length || !selectable"
                                aria-label="Select all rows on this page"
                                @update:model-value="toggleAll"
                            />
                        </div>
                    </th>
                    <th
                        v-for="col in columns"
                        :key="col.name"
                        scope="col"
                        :class="cn('h-9 border-r border-b bg-surface px-0 text-left font-normal', width(col))"
                    >
                        <DropdownMenu>
                            <DropdownMenuTrigger
                                class="group flex h-9 w-full items-center gap-1.5 px-2.5 text-left outline-none hover:bg-accent/60 focus-visible:bg-accent"
                                :aria-label="`Column ${col.name} options`"
                            >
                                <KeyRound v-if="col.primary_key" class="size-3 shrink-0 text-warning" aria-label="Primary key" />
                                <Link2 v-else-if="col.references" class="size-3 shrink-0 text-info" :aria-label="`References ${col.references.table}`" />
                                <Fingerprint v-else-if="col.unique" class="size-3 shrink-0 text-muted-foreground" aria-label="Unique" />
                                <span class="truncate font-mono text-xs font-medium text-foreground">{{ col.name }}</span>
                                <TypeBadge :column="col" class="shrink-0" />
                                <Tooltip v-if="col.hidden">
                                    <TooltipTrigger as-child>
                                        <span class="flex shrink-0 text-muted-foreground"><EyeOff class="size-3" aria-label="Hidden from clients" /></span>
                                    </TooltipTrigger>
                                    <TooltipContent>Hidden from clients: only the service role, the dashboard and hooks can read it</TooltipContent>
                                </Tooltip>
                                <Tooltip v-if="col.system">
                                    <TooltipTrigger as-child>
                                        <span class="flex shrink-0 text-warning"
                                            ><LockKeyhole class="size-3" aria-label="System column"
                                        /></span>
                                    </TooltipTrigger>
                                    <TooltipContent class="max-w-xs"
                                        >System column: kept in sync by Tidepool Auth. Nobody can set, rename, retype or
                                        drop it.</TooltipContent
                                    >
                                </Tooltip>
                                <Tooltip v-else-if="col.read_only">
                                    <TooltipTrigger as-child>
                                        <span class="flex shrink-0 text-muted-foreground"><Lock class="size-3" aria-label="Read-only for clients" /></span>
                                    </TooltipTrigger>
                                    <TooltipContent>Read-only for clients: only hooks and the service role can set it</TooltipContent>
                                </Tooltip>
                                <Tooltip v-if="col.owner">
                                    <TooltipTrigger as-child>
                                        <span class="flex shrink-0 text-brand-text"><UserRound class="size-3" aria-label="Owner column" /></span>
                                    </TooltipTrigger>
                                    <TooltipContent>Owner: set to the signed-in user; clients only see and change their own rows</TooltipContent>
                                </Tooltip>
                                <Tooltip v-if="col.auto">
                                    <TooltipTrigger as-child>
                                        <span class="flex shrink-0 text-muted-foreground"><Clock class="size-3" :aria-label="col.auto === 'updated' ? 'Auto-updated' : 'Set on insert'" /></span>
                                    </TooltipTrigger>
                                    <TooltipContent>
                                        {{ col.auto === 'updated' ? 'Auto-updated: set on insert and on every update' : 'Set automatically on insert' }}
                                    </TooltipContent>
                                </Tooltip>
                                <Tooltip v-if="col.rules?.length">
                                    <TooltipTrigger as-child>
                                        <span class="flex shrink-0 text-muted-foreground"><ShieldCheck class="size-3" aria-label="Validation rules" /></span>
                                    </TooltipTrigger>
                                    <TooltipContent class="max-w-xs">
                                        <span class="block text-muted-foreground">Validation rules</span>
                                        <span class="font-mono">{{ col.rules.join(' · ') }}</span>
                                    </TooltipContent>
                                </Tooltip>
                                <ArrowUp v-if="sortDir(col.name) === 'asc'" class="size-3 shrink-0 text-brand-text" />
                                <ArrowDown v-else-if="sortDir(col.name) === 'desc'" class="size-3 shrink-0 text-brand-text" />
                                <ChevronDown class="ml-auto size-3 shrink-0 text-subtle-foreground opacity-0 group-hover:opacity-100" />
                            </DropdownMenuTrigger>
                            <DropdownMenuContent align="start" class="w-56">
                                <div class="px-2 py-1.5 text-xs text-muted-foreground">
                                    <span class="font-mono text-foreground">{{ col.type }}</span>
                                    <span v-if="col.not_null"> · not null</span>
                                    <span v-if="col.default !== null"> · default {{ col.default }}</span>
                                    <span v-if="col.references" class="block font-mono"
                                        >→ {{ col.references.table }}.{{ col.references.column }}</span
                                    >
                                    <span v-if="col.system" class="block text-warning"
                                        >System column, kept in sync by Tidepool Auth</span
                                    >
                                    <span v-if="col.secret" class="block text-warning">Secret, never shown here</span>
                                    <span v-if="col.hidden || col.read_only || col.owner" class="block">
                                        {{
                                            [col.owner && 'owner', col.hidden && 'hidden from clients', col.read_only && 'read-only for clients']
                                                .filter(Boolean)
                                                .join(' · ')
                                        }}
                                    </span>
                                </div>
                                <template v-if="!col.secret">
                                    <DropdownMenuSeparator />
                                    <DropdownMenuItem @select="emit('sortBy', col.name, true)"><ArrowUp /> Sort ascending</DropdownMenuItem>
                                    <DropdownMenuItem @select="emit('sortBy', col.name, false)"><ArrowDown /> Sort descending</DropdownMenuItem>
                                </template>
                                <template v-if="schemaEditable">
                                    <DropdownMenuSeparator />
                                    <template v-if="!col.system">
                                        <DropdownMenuItem @select="emit('editColumn', col)"
                                            ><Pencil /> Edit column</DropdownMenuItem
                                        >
                                        <DropdownMenuItem @select="emit('renameColumn', col)"
                                            ><TextCursorInput /> Rename column</DropdownMenuItem
                                        >
                                        <DropdownMenuSeparator />
                                    </template>
                                    <DropdownMenuItem @select="emit('toggleAccess', col, 'hidden', !col.hidden)">
                                        <component :is="col.hidden ? Eye : EyeOff" />
                                        {{ col.hidden ? 'Show to clients' : 'Hide from clients' }}
                                    </DropdownMenuItem>
                                    <template v-if="!col.system">
                                        <DropdownMenuItem
                                            @select="emit('toggleAccess', col, 'read_only', !col.read_only)"
                                        >
                                            <component :is="col.read_only ? LockOpen : Lock" />
                                            {{ col.read_only ? 'Make writable' : 'Make read-only' }}
                                        </DropdownMenuItem>
                                        <DropdownMenuSeparator />
                                        <DropdownMenuItem
                                            class="text-destructive focus:text-destructive"
                                            @select="emit('dropColumn', col)"
                                        >
                                            <Trash2 /> Drop column
                                        </DropdownMenuItem>
                                    </template>
                                </template>
                            </DropdownMenuContent>
                        </DropdownMenu>
                    </th>
                    <th v-if="schemaEditable" class="w-full min-w-[56px] border-b bg-surface px-2 text-left">
                        <Button variant="ghost" size="icon-xs" aria-label="Add column" @click="emit('addColumn')"><Plus /></Button>
                    </th>
                    <th v-else class="w-full border-b bg-surface" />
                </tr>
            </thead>
            <tbody>
                <template v-if="loading && !rows.length">
                    <tr v-for="i in skeletonRows" :key="i">
                        <td class="sticky left-0 border-r border-b bg-background px-2 py-2"><Skeleton class="h-3.5 w-8" /></td>
                        <td v-for="col in columns" :key="col.name" class="border-r border-b px-2.5 py-2">
                            <Skeleton class="h-3.5" :style="{ width: `${40 + ((i * 7 + col.name.length * 13) % 50)}%` }" />
                        </td>
                        <td class="border-b" />
                    </tr>
                </template>
                <tr
                    v-for="(row, r) in rows"
                    :key="rowKey(row, r)"
                    :class="cn('group/row', selected.has(rowKey(row, r)) ? 'bg-brand/5' : 'hover:bg-accent/30')"
                    :aria-rowindex="offset + r + 1"
                >
                    <td class="sticky left-0 z-10 border-r border-b bg-background px-2 group-hover/row:bg-surface">
                        <div class="flex items-center gap-1.5">
                            <Checkbox
                                :model-value="selected.has(rowKey(row, r))"
                                :disabled="!selectable"
                                :aria-label="`Select row ${offset + r + 1}`"
                                @update:model-value="toggle(rowKey(row, r), $event)"
                            />
                            <button
                                type="button"
                                class="rounded p-0.5 text-subtle-foreground opacity-0 group-hover/row:opacity-100 hover:bg-accent hover:text-foreground focus-visible:opacity-100"
                                :aria-label="`Open row ${offset + r + 1}`"
                                @click="emit('openRow', row)"
                            >
                                <Maximize2 class="size-3" />
                            </button>
                        </div>
                    </td>
                    <td
                        v-for="(col, c) in columns"
                        :key="col.name"
                        :data-cell="`${r}:${c}`"
                        role="gridcell"
                        :tabindex="active && active.r === r && active.c === c ? 0 : -1"
                        :class="
                            cn(
                                'relative h-[30px] max-w-0 border-r border-b px-2.5 font-mono text-xs whitespace-nowrap outline-none',
                                active && active.r === r && active.c === c && 'ring-1 ring-brand ring-inset',
                                editing && editing.r === r && editing.c === c && !popoverAnchor && 'p-0',
                            )
                        "
                        @click="focusCell(r, c)"
                        @dblclick="startEdit(r, c)"
                    >
                        <input
                            v-if="editing && editing.r === r && editing.c === c && !popoverAnchor"
                            v-model="editing.text"
                            data-cell-input
                            :aria-label="`Edit ${col.name}`"
                            :aria-invalid="!!editing.error"
                            :title="editing.error ?? undefined"
                            :class="
                                cn(
                                    'absolute inset-0 w-full bg-surface-2 px-2.5 font-mono text-xs text-foreground outline-none ring-2 ring-brand ring-inset',
                                    editing.error && 'ring-destructive',
                                )
                            "
                            @keydown="onInputKeydown"
                            @blur="commit()"
                        />
                        <template v-else-if="col.kind === 'boolean' && row[col.name] !== null && row[col.name] !== undefined">
                            <Checkbox
                                :model-value="!!row[col.name]"
                                :disabled="!editable"
                                :aria-label="`${col.name}: ${row[col.name]}`"
                                tabindex="-1"
                                @update:model-value="toggleBool(r, c)"
                            />
                            <span class="ml-2 align-middle text-muted-foreground">{{ row[col.name] ? 'true' : 'false' }}</span>
                        </template>
                        <span v-else-if="row[col.name] === null || row[col.name] === undefined" class="text-subtle-foreground italic">NULL</span>
                        <span
                            v-else
                            :class="
                                cn(
                                    'block truncate',
                                    ['integer', 'real', 'numeric'].includes(col.kind) ? 'text-right text-info' : 'text-foreground',
                                    (col.kind === 'json' || col.kind === 'vector') && 'text-muted-foreground',
                                )
                            "
                            >{{ display(col, row[col.name]) }}</span
                        >
                        <Loader2
                            v-if="saving && editing && editing.r === r && editing.c === c"
                            class="absolute top-1/2 right-1.5 size-3 -translate-y-1/2 animate-spin text-muted-foreground"
                        />
                    </td>
                    <td class="border-b" />
                </tr>
            </tbody>
        </table>

        <slot v-if="!loading && !rows.length" name="empty" />

        <!-- JSON / vector editor -->
        <Popover v-model:open="popoverOpen">
            <PopoverAnchor :reference="popoverAnchor ?? undefined" />
            <PopoverContent v-if="editing && popoverColumn" align="start" class="w-[30rem] max-w-[92vw] p-0" @escape-key-down="cancelEdit">
                <form novalidate class="flex flex-col" @submit.prevent="commit()">
                    <div class="flex items-center gap-2 border-b px-3 py-2">
                        <span class="font-mono text-xs">{{ popoverColumn.name }}</span>
                        <TypeBadge :column="popoverColumn" />
                        <button type="button" class="ml-auto text-[11px] text-muted-foreground hover:text-foreground" @click="formatJson">Format</button>
                    </div>
                    <div class="h-56">
                        <CodeEditor
                            v-model="editing.text"
                            language="json"
                            :label="`Edit ${popoverColumn.name}`"
                            @run="commit()"
                            @save="commit()"
                        />
                    </div>
                    <p v-if="editing.error" class="border-t px-3 py-1.5 text-xs text-destructive" role="alert">{{ editing.error }}</p>
                    <p v-else-if="popoverColumn.kind === 'vector'" class="border-t px-3 py-1.5 text-[11px] text-muted-foreground">
                        A JSON array of {{ popoverColumn.dimensions }} numbers.
                    </p>
                    <div class="flex items-center gap-1.5 border-t px-3 py-2">
                        <Button
                            v-if="!popoverColumn.not_null"
                            type="button"
                            variant="ghost"
                            size="sm"
                            @click="commit(null)"
                        >
                            Set NULL
                        </Button>
                        <span class="ml-auto text-[11px] text-subtle-foreground">⌘↵ to save</span>
                        <Button type="button" variant="outline" size="sm" @click="cancelEdit">Cancel</Button>
                        <Button type="submit" size="sm" :disabled="saving"><Loader2 v-if="saving" class="animate-spin" /> Save</Button>
                    </div>
                </form>
            </PopoverContent>
        </Popover>
    </div>
</template>
