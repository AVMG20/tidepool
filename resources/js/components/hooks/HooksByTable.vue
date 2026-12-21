<script setup lang="ts">
import { ArrowRight, Loader2, Zap } from '@lucide/vue';
import { computed, onMounted } from 'vue';
import { cn } from '@/lib/utils';
import { HOOK_PHASES, PHASE_INFO, parseEvent, type HookOp, type HookPhase } from './templates';
import { useHooks, type Attachment } from './useHooks';

/**
 * Which tables have which hooks in which phase, at a glance. Rows are tables
 * (plus "*" for hooks on every table), columns are the three phases.
 */
const props = withDefaults(defineProps<{ tables?: string[]; compact?: boolean; class?: string }>(), {
    compact: false,
});

const hooks = useHooks();
onMounted(() => void hooks.ensureLoaded());

const rows = computed(() => {
    const names = new Set<string>(hooks.byTable.value.keys());
    const ordered = [...names].sort((a, b) => (a === '*' ? -1 : b === '*' ? 1 : a.localeCompare(b)));
    return ordered.map((table) => {
        const cells: Record<HookPhase, { op: HookOp; a: Attachment }[]> = { before: [], after: [], on: [] };
        for (const a of hooks.byTable.value.get(table) ?? []) {
            const p = parseEvent(a.event);
            if (p) cells[p.phase].push({ op: p.op, a });
        }
        for (const phase of HOOK_PHASES) cells[phase].sort((x, y) => x.op.localeCompare(y.op) || x.a.fn.slug.localeCompare(y.a.fn.slug));
        return { table, cells, known: table === '*' || !props.tables || props.tables.includes(table) };
    });
});
</script>

<template>
    <div :class="cn('overflow-hidden rounded-lg border bg-card', props.class)">
        <div v-if="!hooks.loaded.value" class="flex items-center gap-2 px-4 py-6 text-xs text-muted-foreground">
            <Loader2 class="size-3.5 animate-spin" /> Loading hooks…
        </div>
        <div v-else-if="!rows.length" class="flex flex-col items-center gap-1 px-4 py-8 text-center">
            <Zap class="size-5 text-subtle-foreground" />
            <p class="text-sm font-medium">No table hooks yet</p>
            <p class="max-w-sm text-xs text-muted-foreground">
                Open a table in the table editor and switch to <span class="text-foreground">Hooks</span> to add business
                rules that run on every write.
            </p>
        </div>
        <div v-else class="overflow-x-auto">
            <table class="w-full min-w-[40rem] text-xs">
                <thead>
                    <tr class="border-b bg-surface-2 text-left">
                        <th scope="col" class="px-3 py-2 font-medium text-muted-foreground">Table</th>
                        <th v-for="phase in HOOK_PHASES" :key="phase" scope="col" class="px-3 py-2 font-medium text-muted-foreground">
                            {{ PHASE_INFO[phase].title }}
                            <span v-if="!compact" class="ml-1 font-normal text-subtle-foreground">
                                {{ phase === 'before' ? 'validate' : phase === 'after' ? 'in transaction' : 'after commit' }}
                            </span>
                        </th>
                        <th class="w-8" />
                    </tr>
                </thead>
                <tbody class="divide-y">
                    <tr v-for="row in rows" :key="row.table" class="align-top hover:bg-accent/30">
                        <th scope="row" class="px-3 py-2 text-left font-normal">
                            <span v-if="row.table === '*'" class="text-muted-foreground">every table</span>
                            <span v-else class="font-mono text-foreground">{{ row.table }}</span>
                            <span v-if="!row.known" class="ml-1.5 text-[10px] text-warning">missing</span>
                        </th>
                        <td v-for="phase in HOOK_PHASES" :key="phase" class="px-3 py-2">
                            <div class="flex flex-wrap gap-1">
                                <Link
                                    v-for="c in row.cells[phase]"
                                    :key="`${c.a.fn.id}-${c.a.event}`"
                                    :href="hooks.editUrl(c.a.fn.slug)"
                                    :title="`${c.a.event} → ${c.a.fn.slug}${c.a.fn.enabled ? '' : ' (disabled)'}`"
                                    :class="
                                        cn(
                                            'inline-flex max-w-full items-center gap-1 rounded border bg-surface-2 px-1.5 py-0.5 font-mono text-[11px] hover:border-border-strong hover:text-foreground',
                                            c.a.fn.enabled ? 'text-muted-foreground' : 'text-subtle-foreground line-through',
                                            c.a.fn.build_error && 'border-destructive/40',
                                        )
                                    "
                                >
                                    <span class="text-brand-text">{{ c.op }}</span>
                                    <span class="truncate">{{ c.a.fn.slug }}</span>
                                </Link>
                                <span v-if="!row.cells[phase].length" class="text-subtle-foreground">—</span>
                            </div>
                        </td>
                        <td class="px-2 py-2">
                            <Link
                                v-if="row.table !== '*' && row.known"
                                :href="hooks.hooksUrl(row.table)"
                                :aria-label="`Open hooks for ${row.table}`"
                                class="inline-flex text-subtle-foreground hover:text-foreground"
                            >
                                <ArrowRight class="size-3.5" />
                            </Link>
                        </td>
                    </tr>
                </tbody>
            </table>
        </div>
    </div>
</template>
