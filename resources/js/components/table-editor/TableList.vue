<script setup lang="ts">
import { Eye, Lock, Plus, Search, Table2, UsersRound } from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import { Button } from '@/components/ui/button';
import { formatNumber } from '@/lib/format';
import { cn } from '@/lib/utils';
import type { Table } from '@/types';
import { isUsersTable } from './editor';

const props = defineProps<{
    tables: Table[];
    systemTables: Table[];
    active?: string | null;
    projectRef: string;
    linkQuery?: string;
}>();
defineEmits<{ create: [] }>();

type Tab = 'tables' | 'system';
const tabOfActive = (): Tab => (props.systemTables.some((t) => t.name === props.active) ? 'system' : 'tables');
const tab = ref<Tab>(tabOfActive());
watch(
    () => props.active,
    () => (tab.value = tabOfActive()),
);

const query = ref('');
const shown = computed(() => (tab.value === 'system' ? props.systemTables : props.tables));
const filtered = computed(() => {
    const q = query.value.trim().toLowerCase();
    return q ? shown.value.filter((t) => t.name.toLowerCase().includes(q)) : shown.value;
});
</script>

<template>
    <div class="flex min-h-0 flex-1 flex-col">
        <div class="flex flex-col gap-2 border-b p-3">
            <Button size="sm" class="w-full justify-start" @click="$emit('create')"><Plus /> New table</Button>
            <div class="relative">
                <Search class="pointer-events-none absolute top-1/2 left-2 size-3.5 -translate-y-1/2 text-subtle-foreground" />
                <input
                    v-model="query"
                    type="search"
                    aria-label="Search tables"
                    placeholder="Search tables…"
                    class="h-7 w-full rounded-md border bg-surface-2 pr-2 pl-7 text-xs outline-none placeholder:text-subtle-foreground focus:border-brand/60"
                />
            </div>
        </div>
        <div role="tablist" aria-label="Kind of tables" class="mx-3 my-2 flex h-7 shrink-0 rounded-md border bg-muted p-0.5">
            <button
                v-for="t in (['tables', 'system'] as const)"
                :key="t"
                type="button"
                role="tab"
                :aria-selected="tab === t"
                :class="
                    cn(
                        'flex flex-1 items-center justify-center gap-1.5 rounded text-xs text-muted-foreground transition-colors hover:text-foreground',
                        tab === t && 'bg-accent text-foreground shadow-xs',
                    )
                "
                @click="tab = t"
            >
                {{ t === 'tables' ? 'Tables' : 'System' }}
                <span class="text-[10px] text-subtle-foreground tabular-nums">{{
                    t === 'tables' ? tables.length : systemTables.length
                }}</span>
            </button>
        </div>
        <nav :aria-label="tab === 'system' ? 'System tables' : 'Tables'" class="flex min-h-0 flex-1 flex-col gap-px overflow-y-auto px-2 pb-3">
            <Link
                v-for="t in filtered"
                :key="t.name"
                :href="`/project/${projectRef}/editor/${encodeURIComponent(t.name)}${t.system ? '' : (linkQuery ?? '')}`"
                preserve-scroll
                :aria-current="t.name === active ? 'page' : undefined"
                :class="
                    cn(
                        'group flex h-7 items-center gap-2 rounded-md px-2 text-[13px] text-sidebar-foreground hover:bg-sidebar-accent hover:text-foreground',
                        t.name === active && 'bg-sidebar-accent text-foreground',
                    )
                "
            >
                <component
                    :is="t.system ? Lock : t.type === 'view' ? Eye : isUsersTable(t) ? UsersRound : Table2"
                    class="size-3.5 shrink-0 text-subtle-foreground"
                />
                <span class="min-w-0 flex-1 truncate">{{ t.name }}</span>
                <span v-if="t.type === 'view'" class="rounded border px-1 text-[10px] text-muted-foreground">view</span>
                <span class="font-mono text-[10px] text-subtle-foreground tabular-nums">{{ formatNumber(t.row_count) }}</span>
            </Link>
            <p v-if="!filtered.length" class="px-2 py-4 text-xs text-muted-foreground">
                {{ shown.length ? `No tables match “${query}”.` : 'No tables yet.' }}
            </p>
        </nav>
    </div>
</template>
