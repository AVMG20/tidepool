<script setup lang="ts">
import {
    ArrowRight,
    Bot,
    Check,
    Code2,
    Database,
    FolderOpen,
    HardDrive,
    Rows3,
    Table2,
    Users,
    Webhook,
} from '@lucide/vue';
import { computed } from 'vue';
import CodeBlock from '@/components/CodeBlock.vue';
import CopyField from '@/components/CopyField.vue';
import EmptyState from '@/components/EmptyState.vue';
import BusinessLogicCard from '@/components/hooks/BusinessLogicCard.vue';
import PageHeader from '@/components/PageHeader.vue';
import StatCard from '@/components/StatCard.vue';
import { isUsersTable } from '@/components/table-editor/editor';
import HealthCard from '@/components/project/HealthCard.vue';
import ServiceKeyDialog from '@/components/project/ServiceKeyDialog.vue';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import ProjectLayout from '@/layouts/ProjectLayout.vue';
import { formatBytes, formatDate, formatNumber } from '@/lib/format';
import { claudeMcp, curlSelect, jsClient, mcpUrl, sdkDownload } from '@/lib/snippets';
import type { ActivityTotals, Project, ProjectStats, Table } from '@/types';

const props = defineProps<{ project: Project; stats: ProjectStats; tables: Table[]; health: ActivityTotals }>();

const base = computed(() => `/project/${props.project.ref}`);
const info = computed(() => ({ url: props.project.api_url, ref: props.project.ref, anonKey: props.project.anon_key }));
const usersTable = computed(() => (props.tables.some(isUsersTable) ? 'users' : '_tp_users'));
const firstTable = computed(() => props.tables.find((t) => t.type === 'table')?.name ?? null);

const steps = computed(() => [
    {
        done: props.stats.tables > 0,
        title: 'Create a table',
        body: 'Use the table editor, or let an agent do it through MCP.',
        href: `${base.value}/editor`,
        cta: 'Open table editor',
    },
    {
        done: props.stats.rows > 0,
        title: 'Insert some rows',
        body: 'Add rows in the grid, with SQL, or with the JS client.',
        href: `${base.value}/sql`,
        cta: 'Open SQL editor',
    },
    {
        done: props.stats.functions > 0,
        title: 'Write a Go function',
        body: 'Endpoints and hooks that enforce your business rules.',
        href: `${base.value}/functions`,
        cta: 'Open functions',
    },
    {
        done: false,
        title: 'Connect an agent',
        body: 'Point Claude Code, Cursor or any MCP client at this project.',
        href: `${base.value}/mcp`,
        cta: 'Set up MCP',
    },
]);
</script>

<template>
    <ProjectLayout title="Overview">
        <PageHeader :title="project.name">
            <template #eyebrow>Project</template>
            <template #description>
                <span class="font-mono text-xs">{{ project.ref }}</span>
                <span class="mx-2 text-subtle-foreground">·</span>
                Created {{ formatDate(project.created_at, false) }}
            </template>
            <Button variant="outline" as-child><Link :href="`${base}/sql`">SQL editor</Link></Button>
            <Button as-child><Link :href="`${base}/editor`">Table editor</Link></Button>
        </PageHeader>

        <section aria-label="Usage" class="grid grid-cols-2 gap-3 sm:grid-cols-4">
            <StatCard label="Tables" :value="formatNumber(stats.tables)" :icon="Table2" :href="`${base}/database`" />
            <StatCard label="Rows" :value="formatNumber(stats.rows)" :icon="Rows3" :href="`${base}/editor`" />
            <StatCard label="Database size" :value="formatBytes(stats.size_bytes)" :icon="HardDrive" />
            <StatCard label="Users" :value="formatNumber(stats.users)" :icon="Users" :href="`${base}/editor/${usersTable}`" />
            <StatCard label="Functions" :value="formatNumber(stats.functions)" :icon="Code2" :href="`${base}/functions`" />
            <StatCard label="Webhooks" :value="formatNumber(stats.webhooks)" :icon="Webhook" :href="`${base}/webhooks`" />
            <StatCard label="Buckets" :value="formatNumber(stats.buckets)" :icon="FolderOpen" :href="`${base}/storage`" />
            <StatCard label="MCP" value="Ready" :icon="Bot" :href="`${base}/mcp`" hint="Agents can manage everything" />
        </section>

        <HealthCard v-if="health && (stats.tables || stats.functions || stats.webhooks)" :health="health" :logs-url="`${base}/logs`" />

        <section v-if="stats.tables === 0" aria-labelledby="start-heading" class="rounded-lg border bg-card">
            <div class="border-b px-4 py-3">
                <h2 id="start-heading" class="text-sm font-medium">Get started</h2>
                <p class="text-xs text-muted-foreground">Four steps from an empty database to a working backend.</p>
            </div>
            <ol class="grid divide-y sm:grid-cols-2 sm:divide-y-0 lg:grid-cols-4 lg:divide-x">
                <li v-for="(s, i) in steps" :key="s.title" class="flex flex-col gap-2 p-4">
                    <div class="flex items-center gap-2">
                        <span
                            class="flex size-5 items-center justify-center rounded-full border text-[11px] tabular-nums"
                            :class="s.done ? 'border-brand/40 bg-brand/10 text-brand-text' : 'text-muted-foreground'"
                        >
                            <Check v-if="s.done" class="size-3" />
                            <template v-else>{{ i + 1 }}</template>
                        </span>
                        <span class="text-sm font-medium">{{ s.title }}</span>
                    </div>
                    <p class="text-xs text-muted-foreground">{{ s.body }}</p>
                    <Link :href="s.href" class="mt-auto inline-flex items-center gap-1 text-xs text-brand-text hover:underline">
                        {{ s.cta }} <ArrowRight class="size-3" />
                    </Link>
                </li>
            </ol>
        </section>

        <div class="grid grid-cols-1 gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)]">
            <section aria-labelledby="tables-heading" class="flex flex-col gap-3">
                <div class="flex items-center justify-between">
                    <h2 id="tables-heading" class="text-sm font-medium">Tables</h2>
                    <Link :href="`${base}/database`" class="text-xs text-muted-foreground hover:text-foreground">Schema →</Link>
                </div>
                <EmptyState
                    v-if="tables.length === 0"
                    compact
                    :icon="Database"
                    title="No tables yet"
                    description="Tables you create appear here with their row counts."
                >
                    <Button size="sm" variant="outline" as-child><Link :href="`${base}/editor`">Create a table</Link></Button>
                </EmptyState>
                <ul v-else class="divide-y overflow-hidden rounded-lg border bg-card">
                    <li v-for="t in tables" :key="t.name">
                        <Link
                            :href="`${base}/editor/${encodeURIComponent(t.name)}`"
                            class="flex items-center gap-3 px-4 py-2.5 hover:bg-accent/40"
                        >
                            <Table2 class="size-4 text-muted-foreground" />
                            <span class="min-w-0 flex-1 truncate font-mono text-xs text-foreground">{{ t.name }}</span>
                            <Badge v-if="t.type === 'view'" variant="outline">view</Badge>
                            <span class="text-xs text-muted-foreground tabular-nums">{{ formatNumber(t.row_count) }} rows</span>
                            <span class="hidden text-xs text-subtle-foreground sm:inline">{{ t.columns.length }} cols</span>
                        </Link>
                    </li>
                </ul>

                <div class="mt-3 flex items-center justify-between">
                    <h2 id="logic-heading" class="text-sm font-medium">Business logic</h2>
                    <Link :href="`${base}/functions`" class="text-xs text-muted-foreground hover:text-foreground">Functions →</Link>
                </div>
                <BusinessLogicCard
                    aria-labelledby="logic-heading"
                    :project-ref="project.ref"
                    :first-table="tables.find((t) => t.type !== 'view')?.name ?? null"
                />
            </section>

            <section aria-labelledby="connect-heading" class="flex flex-col gap-3">
                <h2 id="connect-heading" class="text-sm font-medium">Connect</h2>
                <div class="flex flex-col gap-3 rounded-lg border bg-card p-4">
                    <div class="grid gap-3 sm:grid-cols-2">
                        <CopyField label="API URL" :value="project.api_url" />
                        <CopyField label="Project ref" :value="project.ref" />
                    </div>
                    <CopyField
                        label="Anon key"
                        :value="project.anon_key || 'No anon key'"
                        description="Safe in browsers: it can read rows and subscribe to realtime."
                    />
                    <Tabs default-value="js" class="mt-1">
                        <TabsList>
                            <TabsTrigger value="js">JavaScript</TabsTrigger>
                            <TabsTrigger value="curl">curl</TabsTrigger>
                            <TabsTrigger value="mcp">MCP</TabsTrigger>
                        </TabsList>
                        <TabsContent value="js" class="mt-3 flex flex-col gap-2">
                            <CodeBlock :code="sdkDownload(info.url)" language="bash" bare />
                            <CodeBlock :code="jsClient({ ...info, table: firstTable })" language="typescript" title="app.ts" />
                        </TabsContent>
                        <TabsContent value="curl" class="mt-3">
                            <CodeBlock :code="curlSelect({ ...info, table: firstTable })" language="bash" title="Read rows" />
                        </TabsContent>
                        <TabsContent value="mcp" class="mt-3 flex flex-col gap-2">
                            <CodeBlock
                                :code="claudeMcp(mcpUrl(project.api_url, project.ref), 'tp_sk_...')"
                                language="bash"
                                title="Claude Code"
                            />
                            <p class="text-xs text-muted-foreground">
                                Create a service key on the
                                <Link :href="`${base}/api-keys`" class="text-brand-text hover:underline">API keys</Link>
                                page and use it as the bearer token.
                            </p>
                        </TabsContent>
                    </Tabs>
                </div>
                <div class="flex flex-wrap gap-2 text-xs">
                    <Button variant="outline" size="sm" as-child><Link :href="`${base}/docs`">API reference</Link></Button>
                    <Button variant="outline" size="sm" as-child><Link :href="`${base}/api-keys`">API keys</Link></Button>
                    <Button variant="outline" size="sm" as-child><Link :href="`${base}/mcp`">MCP setup</Link></Button>
                </div>
            </section>
        </div>

        <ServiceKeyDialog />
    </ProjectLayout>
</template>
