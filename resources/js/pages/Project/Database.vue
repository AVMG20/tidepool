<script setup lang="ts">
import { router, usePage } from '@inertiajs/vue3';
import { ArrowRight, Database, GitFork, ListTree, Plus, Search, Table2, Terminal, Trash2 } from '@lucide/vue';
import { computed, nextTick, onMounted, ref } from 'vue';
import { toast } from 'vue-sonner';
import EmptyState from '@/components/EmptyState.vue';
import PageHeader from '@/components/PageHeader.vue';
import StatCard from '@/components/StatCard.vue';
import CreateIndexDialog from '@/components/database/CreateIndexDialog.vue';
import TableSchemaCard from '@/components/database/TableSchemaCard.vue';
import HooksByTable from '@/components/hooks/HooksByTable.vue';
import { useHooks } from '@/components/hooks/useHooks';
import { droppable, originLabel, relations } from '@/components/database/schema';
import { Button } from '@/components/ui/button';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useApi } from '@/composables/useApi';
import { useConfirm } from '@/composables/useConfirm';
import ProjectLayout from '@/layouts/ProjectLayout.vue';
import { formatNumber } from '@/lib/format';
import type { Index, ProjectProps, Table } from '@/types';

const props = defineProps<{ tables: Table[] }>();

const page = usePage<ProjectProps>();
const projectRef = computed(() => page.props.project.ref);
const api = useApi();
const confirm = useConfirm();

const hooks = useHooks();
onMounted(() => void hooks.refresh());
const hookTotal = computed(() => [...hooks.byTable.value.values()].reduce((n, list) => n + list.length, 0));

const query = ref('');
const tab = ref('tables');
const indexOpen = ref(false);
const indexTable = ref<string | null>(null);

const filtered = computed(() => {
    const q = query.value.trim().toLowerCase();
    if (!q) return props.tables;
    return props.tables.filter(
        (t) => t.name.toLowerCase().includes(q) || t.columns.some((c) => c.name.toLowerCase().includes(q)),
    );
});
const rels = computed(() => relations(props.tables));
const allIndexes = computed(() => props.tables.flatMap((t) => (t.indexes ?? []).map((ix) => ({ table: t.name, ix }))));
const stats = computed(() => ({
    tables: props.tables.filter((t) => t.type !== 'view').length,
    views: props.tables.filter((t) => t.type === 'view').length,
    columns: props.tables.reduce((n, t) => n + t.columns.length, 0),
    rows: props.tables.reduce((n, t) => n + (t.type === 'view' ? 0 : t.row_count), 0),
}));

function createIndex(table: string | null = null) {
    indexTable.value = table;
    indexOpen.value = true;
}

async function dropIndex(ix: Index) {
    const ok = await confirm({
        title: `Drop index ${ix.name}?`,
        description: `Queries that filter or sort on (${ix.columns.join(', ')}) may get slower. No data is deleted.${ix.unique ? ' Uniqueness will no longer be enforced.' : ''}`,
        confirmText: 'Drop index',
        destructive: true,
    });
    if (!ok) return;
    const res = await api.del(`/indexes/${encodeURIComponent(ix.name)}`);
    if (res.error) {
        toast.error('Could not drop the index', { description: res.error.message });
        return;
    }
    toast.success(`Dropped index ${ix.name}`);
    router.reload({ only: ['tables'] });
}

async function focusTable(name: string) {
    tab.value = 'tables';
    query.value = '';
    await nextTick();
    const el = document.getElementById(`table-${name}`);
    el?.scrollIntoView({ behavior: 'smooth', block: 'start' });
    el?.classList.add('ring-1', 'ring-brand');
    setTimeout(() => el?.classList.remove('ring-1', 'ring-brand'), 1500);
}
</script>

<template>
    <ProjectLayout title="Database" width="wide">
        <PageHeader
            title="Database"
            description="Your schema at a glance: tables and views, their columns and constraints, how they relate, and the indexes behind them."
        >
            <Button variant="outline" size="sm" as-child>
                <Link :href="`/project/${projectRef}/sql`"><Terminal /> SQL editor</Link>
            </Button>
            <Button variant="outline" size="sm" :disabled="!stats.tables" @click="createIndex()"><ListTree /> Create index</Button>
            <Button size="sm" as-child>
                <Link :href="`/project/${projectRef}/editor`"><Plus /> New table</Link>
            </Button>
        </PageHeader>

        <EmptyState
            v-if="!tables.length"
            :icon="Database"
            title="No tables yet"
            description="Create a table in the table editor, run CREATE TABLE in the SQL editor, or ask your agent to design a schema over MCP."
        >
            <Button size="sm" as-child><Link :href="`/project/${projectRef}/editor`"><Plus /> Create a table</Link></Button>
            <Button variant="outline" size="sm" as-child><Link :href="`/project/${projectRef}/mcp`">Connect an agent</Link></Button>
        </EmptyState>

        <template v-else>
            <div class="grid grid-cols-2 gap-3 lg:grid-cols-5">
                <StatCard label="Tables" :value="formatNumber(stats.tables)" :icon="Table2" />
                <StatCard label="Views" :value="formatNumber(stats.views)" />
                <StatCard label="Columns" :value="formatNumber(stats.columns)" />
                <StatCard label="Relations" :value="formatNumber(rels.length)" :icon="GitFork" />
                <StatCard label="Indexes" :value="formatNumber(allIndexes.length)" :icon="ListTree" class="col-span-2 lg:col-span-1" />
            </div>

            <Tabs v-model="tab" class="gap-4">
                <div class="flex flex-wrap items-center justify-between gap-3">
                    <TabsList>
                        <TabsTrigger value="tables">Tables ({{ tables.length }})</TabsTrigger>
                        <TabsTrigger value="relations">Relations ({{ rels.length }})</TabsTrigger>
                        <TabsTrigger value="indexes">Indexes ({{ allIndexes.length }})</TabsTrigger>
                        <TabsTrigger value="hooks">Hooks ({{ hookTotal }})</TabsTrigger>
                    </TabsList>
                    <div v-if="tab === 'tables'" class="relative w-full sm:w-64">
                        <Search class="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-subtle-foreground" />
                        <input
                            v-model="query"
                            type="search"
                            aria-label="Search tables and columns"
                            placeholder="Search tables and columns…"
                            class="h-8 w-full rounded-md border bg-surface-2 pr-2 pl-8 text-sm outline-none placeholder:text-subtle-foreground focus:border-brand/60"
                        />
                    </div>
                </div>

                <TabsContent value="tables" class="mt-0">
                    <div v-if="filtered.length" class="columns-1 gap-4 md:columns-2 2xl:columns-3 [&>*]:mb-4 [&>*]:break-inside-avoid">
                        <TableSchemaCard
                            v-for="t in filtered"
                            :key="t.name"
                            :table="t"
                            :hook-count="hooks.loaded.value ? hooks.countFor(t.name) : null"
                            @create-index="createIndex"
                            @drop-index="dropIndex"
                            @focus-table="focusTable"
                        />
                    </div>
                    <EmptyState v-else :icon="Search" :title="`Nothing matches “${query}”`" description="Search looks at table and column names." compact />
                </TabsContent>

                <TabsContent value="relations" class="mt-0">
                    <EmptyState
                        v-if="!rels.length"
                        :icon="GitFork"
                        title="No foreign keys yet"
                        description="Add a reference when you create or edit a column (for example comments.post_id → posts.id) and it shows up here."
                        compact
                    />
                    <div v-else class="overflow-hidden rounded-lg border bg-card">
                        <div
                            v-for="(r, i) in rels"
                            :key="i"
                            class="grid grid-cols-[1fr_auto_1fr] items-center gap-3 border-b px-4 py-3 last:border-b-0 sm:grid-cols-[1fr_10rem_1fr]"
                        >
                            <button
                                type="button"
                                class="flex min-w-0 items-center gap-2 justify-self-start rounded-md border bg-surface-2 px-2.5 py-1.5 text-left hover:border-border-strong"
                                @click="focusTable(r.from)"
                            >
                                <Table2 class="size-3.5 shrink-0 text-muted-foreground" />
                                <span class="truncate font-mono text-xs">
                                    {{ r.from }}<span class="text-muted-foreground">.</span><span class="text-info">{{ r.column }}</span>
                                </span>
                            </button>
                            <div class="flex flex-col items-center gap-0.5 text-[10px] text-muted-foreground">
                                <div class="flex w-full items-center">
                                    <span class="h-px flex-1 bg-border-strong" />
                                    <ArrowRight class="size-3.5 text-subtle-foreground" />
                                </div>
                                <span class="hidden sm:block">{{ r.onDelete ? `on delete ${r.onDelete.toLowerCase()}` : 'references' }}</span>
                            </div>
                            <button
                                type="button"
                                class="flex min-w-0 items-center gap-2 justify-self-end rounded-md border bg-surface-2 px-2.5 py-1.5 text-left hover:border-border-strong sm:justify-self-start"
                                @click="focusTable(r.to)"
                            >
                                <Table2 class="size-3.5 shrink-0 text-muted-foreground" />
                                <span class="truncate font-mono text-xs">
                                    {{ r.to }}<span class="text-muted-foreground">.</span><span class="text-warning">{{ r.toColumn }}</span>
                                </span>
                            </button>
                        </div>
                    </div>
                </TabsContent>

                <TabsContent value="indexes" class="mt-0">
                    <div class="overflow-x-auto rounded-lg border bg-card">
                        <table class="w-full text-xs">
                            <thead class="border-b bg-surface-2 text-muted-foreground">
                                <tr class="[&>th]:px-3 [&>th]:py-2 [&>th]:text-left [&>th]:font-medium">
                                    <th>Name</th>
                                    <th>Table</th>
                                    <th>Columns</th>
                                    <th>Kind</th>
                                    <th class="w-10"><span class="sr-only">Actions</span></th>
                                </tr>
                            </thead>
                            <tbody>
                                <tr v-for="{ table, ix } in allIndexes" :key="ix.name" class="border-b last:border-b-0 [&>td]:px-3 [&>td]:py-2">
                                    <td class="font-mono text-foreground">{{ ix.name }}</td>
                                    <td>
                                        <button type="button" class="font-mono hover:text-brand-text" @click="focusTable(table)">{{ table }}</button>
                                    </td>
                                    <td class="font-mono text-muted-foreground">{{ ix.columns.join(', ') }}</td>
                                    <td>
                                        <span
                                            :class="[
                                                'rounded border px-1.5 py-px text-[10px]',
                                                ix.unique ? 'border-brand/30 bg-brand/10 text-brand-text' : 'text-muted-foreground',
                                            ]"
                                            >{{ originLabel(ix) }}</span
                                        >
                                    </td>
                                    <td>
                                        <Button v-if="droppable(ix)" variant="ghost" size="icon-xs" :aria-label="`Drop index ${ix.name}`" @click="dropIndex(ix)">
                                            <Trash2 />
                                        </Button>
                                    </td>
                                </tr>
                                <tr v-if="!allIndexes.length">
                                    <td colspan="5" class="px-3 py-8 text-center text-muted-foreground">
                                        No indexes yet. Add one on columns you filter or sort by often.
                                        <Button variant="link" size="sm" class="px-1" @click="createIndex()">Create index</Button>
                                    </td>
                                </tr>
                            </tbody>
                        </table>
                    </div>
                    <p class="mt-2 text-xs text-muted-foreground">
                        Primary key and unique-constraint indexes are part of the table definition; change them by editing the column.
                    </p>
                </TabsContent>

                <TabsContent value="hooks" class="mt-0 flex flex-col gap-2">
                    <p class="text-xs text-muted-foreground">
                        Which tables run which Go hooks: <span class="text-foreground">before</span> the row is written,
                        <span class="text-foreground">after</span> it in the same transaction, and
                        <span class="text-foreground">on</span> commit, asynchronously. Click a table to manage its hooks.
                    </p>
                    <HooksByTable :tables="tables.map((t) => t.name)" />
                </TabsContent>
            </Tabs>
        </template>

        <CreateIndexDialog v-model:open="indexOpen" :tables="tables" :initial-table="indexTable" />
    </ProjectLayout>
</template>
