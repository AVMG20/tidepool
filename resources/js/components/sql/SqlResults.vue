<script setup lang="ts">
import { AlertCircle, Braces, CheckCircle2, Download, FileSpreadsheet, Loader2, TerminalSquare } from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import DataGrid from '@/components/DataGrid.vue';
import { Button } from '@/components/ui/button';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { download, formatDuration, formatNumber, toCSV } from '@/lib/format';
import { cn } from '@/lib/utils';
import { statementVerb } from './split';
import type { RunState } from './types';

const props = defineProps<{ run: RunState | null; running: boolean; modKey: string }>();
const emit = defineEmits<{ 'show-error': [] }>();

/** Index into results, or -1 for the error tab. */
const active = ref(0);

watch(
    () => props.run,
    (run) => {
        if (!run) return;
        active.value = run.error ? -1 : Math.max(0, run.results.length - 1);
    },
);

const current = computed(() => (props.run && active.value >= 0 ? props.run.results[active.value] : undefined));
const hasRows = computed(() => !!current.value?.columns?.length);

function label(i: number) {
    const r = props.run!.results[i]!;
    return `${i + 1} · ${statementVerb(r.statement)}`;
}

function count(i: number) {
    const r = props.run!.results[i]!;
    return r.columns?.length ? (r.rows?.length ?? 0) : r.rows_affected;
}

function exportAs(kind: 'csv' | 'json') {
    const r = current.value;
    if (!r?.columns) return;
    const rows = r.rows ?? [];
    const stamp = new Date().toISOString().slice(0, 19).replace(/[:T]/g, '-');
    if (kind === 'csv') {
        download(`query-${stamp}.csv`, toCSV(r.columns, rows), 'text/csv');
    } else {
        const objects = rows.map((row) => Object.fromEntries(r.columns!.map((c, i) => [c, row[i]])));
        download(`query-${stamp}.json`, JSON.stringify(objects, null, 2), 'application/json');
    }
}
</script>

<template>
    <section class="flex h-full min-h-0 flex-col bg-background" aria-label="Results">
        <!-- Running, with nothing to show yet -->
        <div v-if="running && !run" class="flex flex-1 items-center justify-center gap-2 text-sm text-muted-foreground">
            <Loader2 class="size-4 animate-spin" /> Running…
        </div>

        <!-- Nothing ran yet -->
        <div v-else-if="!run" class="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center">
            <div class="flex size-10 items-center justify-center rounded-lg border bg-surface-2 text-muted-foreground">
                <TerminalSquare class="size-5" />
            </div>
            <div class="flex flex-col gap-1">
                <p class="text-sm font-medium">Run a query to see results</p>
                <p class="text-sm text-muted-foreground">
                    Press
                    <kbd class="rounded border bg-surface-2 px-1.5 py-0.5 font-mono text-[11px]">{{ modKey }} ↵</kbd>
                    to run the selection, or the whole script when nothing is selected. Each statement gets its own tab.
                </p>
                <p class="text-xs text-subtle-foreground">
                    Raw SQL skips hooks, validation rules and <code class="font-mono">updated()</code> timestamps.
                    <a href="/docs/hooks" target="_blank" class="text-brand-text hover:underline">Hooks docs</a>
                </p>
            </div>
        </div>

        <template v-else>
            <div class="flex h-9 shrink-0 items-center gap-1 overflow-x-auto border-b bg-surface px-2" role="tablist">
                <button
                    v-for="(r, i) in run.results"
                    :key="i"
                    type="button"
                    role="tab"
                    :aria-selected="active === i"
                    :title="r.statement"
                    :class="
                        cn(
                            'flex h-7 shrink-0 items-center gap-1.5 rounded px-2 font-mono text-xs text-muted-foreground hover:bg-accent hover:text-foreground',
                            active === i && 'bg-accent text-foreground',
                        )
                    "
                    @click="active = i"
                >
                    <CheckCircle2 class="size-3 text-brand-text" />
                    {{ label(i) }}
                    <span class="rounded bg-secondary px-1 text-[10px] text-muted-foreground tabular-nums">{{
                        formatNumber(count(i))
                    }}</span>
                </button>
                <button
                    v-if="run.error"
                    type="button"
                    role="tab"
                    :aria-selected="active === -1"
                    :class="
                        cn(
                            'flex h-7 shrink-0 items-center gap-1.5 rounded px-2 font-mono text-xs text-destructive hover:bg-destructive/10',
                            active === -1 && 'bg-destructive/10',
                        )
                    "
                    @click="active = -1"
                >
                    <AlertCircle class="size-3" />
                    Error{{ run.error.statementIndex !== undefined ? ` · statement ${run.error.statementIndex + 1}` : '' }}
                </button>
                <Loader2 v-if="running" class="ml-2 size-3.5 animate-spin text-muted-foreground" />
            </div>

            <!-- Error -->
            <div v-if="active === -1 && run.error" class="flex-1 overflow-auto p-4">
                <div class="flex flex-col gap-3 rounded-lg border border-destructive/30 bg-destructive/5 p-4" role="alert">
                    <div class="flex items-start gap-2">
                        <AlertCircle class="mt-0.5 size-4 shrink-0 text-destructive" />
                        <div class="flex min-w-0 flex-col gap-1">
                            <p class="text-sm font-medium text-foreground">
                                <template v-if="run.error.statementIndex !== undefined">
                                    Statement {{ run.error.statementIndex + 1 }} failed
                                </template>
                                <template v-else>Query failed</template>
                            </p>
                            <p class="font-mono text-xs break-words text-destructive">{{ run.error.message }}</p>
                        </div>
                    </div>
                    <pre
                        v-if="run.error.statement"
                        class="max-h-48 overflow-auto rounded-md border bg-code p-3 font-mono text-xs leading-5 text-foreground/80"
                        >{{ run.error.statement }}</pre
                    >
                    <div class="flex items-center gap-3 text-xs text-muted-foreground">
                        <Button
                            v-if="run.error.statementIndex !== undefined"
                            variant="outline"
                            size="xs"
                            @click="emit('show-error')"
                            >Show in editor</Button
                        >
                        <span v-if="run.results.length">
                            {{ run.results.length }} earlier statement{{ run.results.length === 1 ? '' : 's' }} ran;
                            their results are in the tabs above. Writes outside a transaction were kept.
                        </span>
                    </div>
                </div>
            </div>

            <!-- Rows -->
            <div v-else-if="current && hasRows" class="flex min-h-0 flex-1 flex-col">
                <DataGrid
                    :key="`${run.ranAt}-${active}`"
                    :class="(current.rows?.length ?? 0) ? 'flex-1' : ''"
                    :columns="current.columns ?? []"
                    :rows="current.rows ?? []"
                />
                <p v-if="!(current.rows?.length ?? 0)" class="p-4 text-center text-xs text-muted-foreground">
                    No rows returned.
                </p>
            </div>
            <div v-else-if="current" class="flex flex-1 flex-col items-center justify-center gap-1 text-center">
                <CheckCircle2 class="size-5 text-brand-text" />
                <p class="text-sm font-medium">Success</p>
                <p class="text-xs text-muted-foreground">
                    {{ formatNumber(current.rows_affected) }} row{{ current.rows_affected === 1 ? '' : 's' }} affected<template
                        v-if="current.last_insert_id"
                        >· last insert id {{ current.last_insert_id }}</template
                    >
                </p>
            </div>

            <footer
                class="flex h-8 shrink-0 items-center gap-4 border-t bg-surface px-3 font-mono text-[11px] text-muted-foreground"
            >
                <template v-if="current">
                    <span v-if="hasRows">{{ formatNumber(current.rows?.length ?? 0) }} rows</span>
                    <span v-if="current.rows_affected">{{ formatNumber(current.rows_affected) }} affected</span>
                    <span v-if="current.last_insert_id">last id {{ current.last_insert_id }}</span>
                    <span>{{ formatDuration(current.duration_ms) }}</span>
                </template>
                <span class="hidden sm:inline">total {{ formatDuration(run.totalMs) }}</span>
                <div class="ml-auto flex min-w-0 items-center gap-3">
                    <span class="hidden truncate font-sans text-subtle-foreground lg:inline">
                        Raw SQL skips hooks, validation rules and updated() timestamps ·
                        <a href="/docs/hooks" target="_blank" class="text-brand-text hover:underline">Hooks docs</a>
                    </span>
                    <DropdownMenu v-if="hasRows">
                        <DropdownMenuTrigger as-child>
                            <Button variant="ghost" size="xs" class="font-sans"><Download /> Export</Button>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent align="end">
                            <DropdownMenuItem @select="exportAs('csv')"><FileSpreadsheet /> Download CSV</DropdownMenuItem>
                            <DropdownMenuItem @select="exportAs('json')"><Braces /> Download JSON</DropdownMenuItem>
                        </DropdownMenuContent>
                    </DropdownMenu>
                </div>
            </footer>
        </template>
    </section>
</template>
