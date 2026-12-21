<script setup lang="ts">
import {
    ChevronRight,
    FileCode2,
    History,
    MoreHorizontal,
    Pencil,
    Plus,
    Search,
    Sparkles,
    Table2,
    Trash2,
    XCircle,
} from '@lucide/vue';
import { computed, nextTick, ref } from 'vue';
import TypeBadge from '@/components/TypeBadge.vue';
import { Button } from '@/components/ui/button';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { formatDuration, timeAgo } from '@/lib/format';
import { cn } from '@/lib/utils';
import type { SavedQuery, Table } from '@/types';
import type { HistoryEntry } from './history';
import { sqlTemplates, type SqlTemplate } from './templates';

const props = defineProps<{
    queries: SavedQuery[];
    history: HistoryEntry[];
    tables: Table[];
    activeSavedId?: number;
}>();

const emit = defineEmits<{
    new: [];
    open: [query: SavedQuery];
    rename: [query: SavedQuery, name: string];
    delete: [query: SavedQuery];
    template: [template: SqlTemplate];
    history: [entry: HistoryEntry];
    'clear-history': [];
    insert: [text: string];
}>();

const search = ref('');
const open = ref<Record<string, boolean>>({ saved: true, templates: true, history: false, tables: false });
const expandedTable = ref<string | null>(null);

const q = computed(() => search.value.trim().toLowerCase());
const savedFiltered = computed(() =>
    props.queries.filter((x) => !q.value || x.name.toLowerCase().includes(q.value) || x.sql.toLowerCase().includes(q.value)),
);
const templatesFiltered = computed(() =>
    sqlTemplates.filter((t) => !q.value || t.name.toLowerCase().includes(q.value)),
);
const historyFiltered = computed(() => props.history.filter((h) => !q.value || h.sql.toLowerCase().includes(q.value)));
const tablesFiltered = computed(() => props.tables.filter((t) => !q.value || t.name.toLowerCase().includes(q.value)));

const renaming = ref<number | null>(null);
const renameValue = ref('');
const renameInput = ref<HTMLInputElement[]>();

async function startRename(query: SavedQuery) {
    renaming.value = query.id;
    renameValue.value = query.name;
    await nextTick();
    renameInput.value?.[0]?.focus();
    renameInput.value?.[0]?.select();
}

function commitRename(query: SavedQuery) {
    const name = renameValue.value.trim();
    renaming.value = null;
    if (name && name !== query.name) emit('rename', query, name);
}

function firstLine(sql: string) {
    return sql.replace(/^\s*--[^\n]*\n/gm, '').trim().split('\n')[0] ?? '';
}
</script>

<template>
    <div class="flex min-h-0 flex-1 flex-col">
        <div class="flex shrink-0 items-center gap-2 border-b p-2">
            <div class="relative flex-1">
                <Search class="pointer-events-none absolute top-1/2 left-2 size-3.5 -translate-y-1/2 text-subtle-foreground" />
                <input
                    v-model="search"
                    type="search"
                    placeholder="Search queries"
                    aria-label="Search queries"
                    class="h-7 w-full rounded-md border bg-surface-2 pr-2 pl-7 text-xs outline-none placeholder:text-subtle-foreground focus:border-brand/60"
                />
            </div>
            <Button variant="outline" size="icon-sm" aria-label="New query" title="New query" @click="emit('new')">
                <Plus />
            </Button>
        </div>

        <div class="min-h-0 flex-1 overflow-y-auto py-1 text-[13px]">
            <!-- Saved -->
            <section>
                <button
                    type="button"
                    class="flex w-full items-center gap-1 px-3 py-1.5 label-xs hover:text-foreground"
                    :aria-expanded="open.saved"
                    @click="open.saved = !open.saved"
                >
                    <ChevronRight :class="cn('size-3 transition-transform', open.saved && 'rotate-90')" />
                    Saved queries
                    <span class="ml-auto font-mono normal-case">{{ queries.length }}</span>
                </button>
                <ul v-if="open.saved" class="flex flex-col px-1.5 pb-2">
                    <li v-if="!savedFiltered.length" class="px-2 py-1.5 text-xs text-subtle-foreground">
                        {{ queries.length ? 'No matches.' : 'Save a query with ⌘S to keep it here.' }}
                    </li>
                    <li v-for="query in savedFiltered" :key="query.id" class="group relative">
                        <input
                            v-if="renaming === query.id"
                            ref="renameInput"
                            v-model="renameValue"
                            aria-label="Query name"
                            class="h-7 w-full rounded-md border border-brand/60 bg-surface-2 px-2 text-xs outline-none"
                            @keydown.enter.prevent="commitRename(query)"
                            @keydown.esc.prevent="renaming = null"
                            @blur="commitRename(query)"
                        />
                        <button
                            v-else
                            type="button"
                            :class="
                                cn(
                                    'flex w-full items-center gap-2 rounded-md px-2 py-1.5 pr-8 text-left text-muted-foreground hover:bg-sidebar-accent hover:text-foreground',
                                    activeSavedId === query.id && 'bg-sidebar-accent text-foreground',
                                )
                            "
                            :title="firstLine(query.sql)"
                            @click="emit('open', query)"
                            @dblclick="startRename(query)"
                        >
                            <FileCode2 class="size-3.5 shrink-0" />
                            <span class="truncate">{{ query.name }}</span>
                        </button>
                        <DropdownMenu v-if="renaming !== query.id">
                            <DropdownMenuTrigger
                                class="absolute top-1/2 right-1 flex size-6 -translate-y-1/2 items-center justify-center rounded text-muted-foreground opacity-0 group-hover:opacity-100 hover:bg-accent hover:text-foreground focus-visible:opacity-100 data-[state=open]:opacity-100"
                                :aria-label="`Actions for ${query.name}`"
                            >
                                <MoreHorizontal class="size-3.5" />
                            </DropdownMenuTrigger>
                            <DropdownMenuContent align="start" side="right">
                                <DropdownMenuItem @select="startRename(query)"><Pencil /> Rename</DropdownMenuItem>
                                <DropdownMenuSeparator />
                                <DropdownMenuItem class="text-destructive" @select="emit('delete', query)">
                                    <Trash2 class="text-destructive" /> Delete
                                </DropdownMenuItem>
                            </DropdownMenuContent>
                        </DropdownMenu>
                    </li>
                </ul>
            </section>

            <!-- Templates -->
            <section>
                <button
                    type="button"
                    class="flex w-full items-center gap-1 px-3 py-1.5 label-xs hover:text-foreground"
                    :aria-expanded="open.templates"
                    @click="open.templates = !open.templates"
                >
                    <ChevronRight :class="cn('size-3 transition-transform', open.templates && 'rotate-90')" />
                    Templates
                </button>
                <ul v-if="open.templates" class="flex flex-col px-1.5 pb-2">
                    <li v-for="t in templatesFiltered" :key="t.name">
                        <button
                            type="button"
                            class="flex w-full items-start gap-2 rounded-md px-2 py-1.5 text-left text-muted-foreground hover:bg-sidebar-accent hover:text-foreground"
                            @click="emit('template', t)"
                        >
                            <Sparkles class="mt-0.5 size-3.5 shrink-0" />
                            <span class="flex min-w-0 flex-col">
                                <span class="truncate">{{ t.name }}</span>
                                <span class="truncate text-[11px] text-subtle-foreground">{{ t.description }}</span>
                            </span>
                        </button>
                    </li>
                </ul>
            </section>

            <!-- Tables -->
            <section>
                <button
                    type="button"
                    class="flex w-full items-center gap-1 px-3 py-1.5 label-xs hover:text-foreground"
                    :aria-expanded="open.tables"
                    @click="open.tables = !open.tables"
                >
                    <ChevronRight :class="cn('size-3 transition-transform', open.tables && 'rotate-90')" />
                    Tables
                    <span class="ml-auto font-mono normal-case">{{ tables.length }}</span>
                </button>
                <ul v-if="open.tables" class="flex flex-col px-1.5 pb-2">
                    <li v-if="!tablesFiltered.length" class="px-2 py-1.5 text-xs text-subtle-foreground">No tables yet.</li>
                    <li v-for="t in tablesFiltered" :key="t.name">
                        <div class="group flex items-center rounded-md hover:bg-sidebar-accent">
                            <button
                                type="button"
                                class="flex size-6 shrink-0 items-center justify-center text-subtle-foreground"
                                :aria-label="`Show columns of ${t.name}`"
                                :aria-expanded="expandedTable === t.name"
                                @click="expandedTable = expandedTable === t.name ? null : t.name"
                            >
                                <ChevronRight :class="cn('size-3 transition-transform', expandedTable === t.name && 'rotate-90')" />
                            </button>
                            <button
                                type="button"
                                class="flex min-w-0 flex-1 items-center gap-2 py-1.5 pr-2 text-left font-mono text-xs text-muted-foreground hover:text-foreground"
                                title="Insert the table name"
                                @click="emit('insert', t.name)"
                            >
                                <Table2 class="size-3.5 shrink-0" />
                                <span class="truncate">{{ t.name }}</span>
                            </button>
                        </div>
                        <ul v-if="expandedTable === t.name" class="mb-1 ml-6 flex flex-col border-l pl-2">
                            <li v-for="c in t.columns" :key="c.name">
                                <button
                                    type="button"
                                    class="flex w-full items-center justify-between gap-2 rounded px-1.5 py-1 font-mono text-[11px] text-muted-foreground hover:bg-sidebar-accent hover:text-foreground"
                                    @click="emit('insert', c.name)"
                                >
                                    <span class="truncate">{{ c.name }}</span>
                                    <TypeBadge :column="c" />
                                </button>
                            </li>
                        </ul>
                    </li>
                </ul>
            </section>

            <!-- History -->
            <section>
                <div class="flex items-center">
                    <button
                        type="button"
                        class="flex flex-1 items-center gap-1 px-3 py-1.5 label-xs hover:text-foreground"
                        :aria-expanded="open.history"
                        @click="open.history = !open.history"
                    >
                        <ChevronRight :class="cn('size-3 transition-transform', open.history && 'rotate-90')" />
                        History
                        <span class="ml-auto font-mono normal-case">{{ history.length }}</span>
                    </button>
                    <button
                        v-if="open.history && history.length"
                        type="button"
                        class="mr-2 text-[11px] text-subtle-foreground hover:text-foreground"
                        @click="emit('clear-history')"
                    >
                        Clear
                    </button>
                </div>
                <ul v-if="open.history" class="flex flex-col px-1.5 pb-2">
                    <li v-if="!historyFiltered.length" class="px-2 py-1.5 text-xs text-subtle-foreground">
                        Queries you run are listed here (this browser only).
                    </li>
                    <li v-for="h in historyFiltered" :key="h.id">
                        <button
                            type="button"
                            class="flex w-full items-start gap-2 rounded-md px-2 py-1.5 text-left hover:bg-sidebar-accent"
                            :title="h.error ?? h.sql"
                            @click="emit('history', h)"
                        >
                            <XCircle v-if="!h.ok" class="mt-0.5 size-3.5 shrink-0 text-destructive" />
                            <History v-else class="mt-0.5 size-3.5 shrink-0 text-subtle-foreground" />
                            <span class="flex min-w-0 flex-col">
                                <span class="truncate font-mono text-[11px] text-foreground/80">{{ firstLine(h.sql) }}</span>
                                <span class="text-[10px] text-subtle-foreground">
                                    {{ timeAgo(h.at) }} · {{ formatDuration(h.durationMs) }}
                                    <template v-if="h.rows !== undefined"> · {{ h.rows }} rows</template>
                                </span>
                            </span>
                        </button>
                    </li>
                </ul>
            </section>
        </div>
    </div>
</template>
