<script setup lang="ts">
import { usePage } from '@inertiajs/vue3';
import {
    BookOpen,
    Bot,
    Code2,
    Download,
    Eye,
    FileText,
    FolderOpen,
    KeyRound,
    Radio,
    Search,
    Table2,
    Users,
    Webhook,
} from '@lucide/vue';
import { computed, nextTick, ref, watch } from 'vue';
import CodeBlock from '@/components/CodeBlock.vue';
import CopyField from '@/components/CopyField.vue';
import EmptyState from '@/components/EmptyState.vue';
import TypeBadge from '@/components/TypeBadge.vue';
import DocText from '@/components/apidocs/DocText.vue';
import DocToc from '@/components/apidocs/DocToc.vue';
import ExampleBlock from '@/components/apidocs/ExampleBlock.vue';
import { tableExamples, vectorColumn, type DocContext } from '@/components/apidocs/examples';
import { guideSections } from '@/components/apidocs/sections';
import { Input } from '@/components/ui/input';
import ProjectLayout from '@/layouts/ProjectLayout.vue';
import { formatNumber } from '@/lib/format';
import { npmInstall } from '@/lib/snippets';
import { cn } from '@/lib/utils';
import type { ProjectProps, Table } from '@/types';

const props = defineProps<{
    tables: Table[] | null;
    section?: string | null;
    openapi_url: string;
    llms_url: string;
    mcp_url: string;
}>();

const page = usePage<ProjectProps>();
const project = computed(() => page.props.project);
const tables = computed(() => props.tables ?? []);

/** Table sections are prefixed so a table called "storage" or "users" never shadows a guide. */
const TABLE_PREFIX = 'table-';
const tableSection = (name: string) => `${TABLE_PREFIX}${name}`;
const docsHref = (section = '') => `/project/${project.value.ref}/docs${section ? `/${encodeURIComponent(section)}` : ''}`;

// ---- Preferences (remembered per browser) -------------------------------------------

function stored<T extends string>(key: string, fallback: T, allowed: T[]): T {
    try {
        const v = localStorage.getItem(key) as T | null;
        return v && allowed.includes(v) ? v : fallback;
    } catch {
        return fallback;
    }
}
const lang = ref<'js' | 'curl'>(stored('tidepool.docs.lang', 'js', ['js', 'curl']));
const keyKind = ref<'anon' | 'service'>(stored('tidepool.docs.key', 'anon', ['anon', 'service']));
watch([lang, keyKind], ([l, k]) => {
    try {
        localStorage.setItem('tidepool.docs.lang', l);
        localStorage.setItem('tidepool.docs.key', k);
    } catch {
        // Private mode: the choice just isn't remembered.
    }
});

const ctx = computed<DocContext>(() => {
    const anon = project.value.anon_key || 'TIDEPOOL_ANON_KEY';
    return keyKind.value === 'anon'
        ? { url: project.value.api_url, ref: project.value.ref, key: anon, jsKey: `'${anon}'`, service: false }
        : {
              url: project.value.api_url,
              ref: project.value.ref,
              key: '$TIDEPOOL_SERVICE_KEY',
              jsKey: 'process.env.TIDEPOOL_SERVICE_KEY',
              service: true,
          };
});

// ---- Sections --------------------------------------------------------------------------

const guides = computed(() => guideSections(ctx.value, props.mcp_url));

const nav = [
    { id: 'introduction', label: 'Introduction', icon: BookOpen },
    { id: 'authentication', label: 'Authentication', icon: KeyRound },
];
const moreNav = [
    { id: 'users', label: 'Users', icon: Users },
    { id: 'storage', label: 'Storage', icon: FolderOpen },
    { id: 'functions', label: 'Functions', icon: Code2 },
    { id: 'realtime', label: 'Realtime', icon: Radio },
    { id: 'webhooks', label: 'Webhooks', icon: Webhook },
    { id: 'mcp', label: 'MCP', icon: Bot },
];

const current = computed(() => props.section || 'introduction');
const guide = computed(() => guides.value[current.value] ?? null);
const table = computed<Table | null>(() => {
    if (current.value.startsWith(TABLE_PREFIX)) {
        const name = current.value.slice(TABLE_PREFIX.length);
        return tables.value.find((t) => t.name === name) ?? null;
    }
    // Older links used the bare table name.
    if (current.value === 'introduction' || guide.value) return null;
    return tables.value.find((t) => t.name === current.value) ?? null;
});
const activeTable = computed(() => table.value?.name ?? null);
const examples = computed(() => (table.value ? tableExamples(table.value, ctx.value) : []));
const tableToc = computed(() => [{ id: 'columns', title: 'Columns' }, ...examples.value.map((e) => ({ id: e.id, title: e.title }))]);

const introToc = [
    { id: 'connecting', title: 'Connecting' },
    { id: 'base-urls', title: 'Base URLs' },
    { id: 'tables-and-views', title: 'Tables and views' },
    { id: 'machine-readable-docs', title: 'Machine-readable docs' },
];

const tableSearch = ref('');
const shownTables = computed(() => {
    const q = tableSearch.value.trim().toLowerCase();
    return q ? tables.value.filter((t) => t.name.toLowerCase().includes(q)) : tables.value;
});

const openapiYaml = computed(() => props.openapi_url);
const openapiJson = computed(() => props.openapi_url.replace(/\.ya?ml$/, '.json'));

const baseUrls = computed(() => {
    const u = project.value.api_url;
    const r = project.value.ref;
    return [
        { label: 'REST', value: `${u}/rest/v1/${r}` },
        { label: 'Auth', value: `${u}/auth/v1/${r}` },
        { label: 'Storage', value: `${u}/storage/v1/${r}` },
        { label: 'Functions', value: `${u}/functions/v1/${r}` },
        { label: 'Realtime', value: `${u.replace(/^http/, 'ws')}/realtime/v1/${r}` },
        { label: 'Management API', value: `${u}/api/v1/projects/${r}` },
        { label: 'MCP', value: props.mcp_url },
    ];
});

const setup = computed(() =>
    lang.value === 'js'
        ? `${npmInstall}

import { createClient } from '@tidepool/js'
// Without a bundler: import { createClient } from '${project.value.api_url}/sdk/tidepool.js'

const tp = createClient(
  '${project.value.api_url}',
  '${project.value.ref}',
  ${ctx.value.jsKey}
)`
        : `export TIDEPOOL_URL='${project.value.api_url}'
export TIDEPOOL_REF='${project.value.ref}'
${ctx.value.service ? "export TIDEPOOL_SERVICE_KEY='tp_sk_…'" : `export TIDEPOOL_ANON_KEY='${ctx.value.key}'`}

# The OpenAPI document for every table
curl "$TIDEPOOL_URL/rest/v1/$TIDEPOOL_REF/" \\
  -H "Authorization: Bearer ${ctx.value.service ? '$TIDEPOOL_SERVICE_KEY' : '$TIDEPOOL_ANON_KEY'}"`,
);

// Start each section at the top (unless the URL points at an anchor).
const scroller = ref<HTMLElement>();
watch(current, async () => {
    await nextTick();
    if (!window.location.hash) scroller.value?.scrollTo({ top: 0 });
});

function navClass(active: boolean) {
    return cn(
        'flex items-center gap-2 rounded-md px-2 py-1.5 text-sm text-muted-foreground hover:bg-sidebar-accent hover:text-foreground',
        active && 'bg-sidebar-accent text-foreground',
    );
}
</script>

<template>
    <ProjectLayout title="API docs" sidebar-title="API docs" flush>
        <template #sidebar>
            <nav aria-label="API docs" class="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto p-3">
                <div class="flex flex-col gap-0.5">
                    <p class="px-2 pb-1 label-xs">Getting started</p>
                    <Link
                        v-for="n in nav"
                        :key="n.id"
                        :href="docsHref(n.id === 'introduction' ? '' : n.id)"
                        :aria-current="current === n.id ? 'page' : undefined"
                        :class="navClass(current === n.id)"
                    >
                        <component :is="n.icon" class="size-4 shrink-0" /> {{ n.label }}
                    </Link>
                </div>
                <div class="flex flex-col gap-0.5">
                    <p class="px-2 pb-1 label-xs">Tables & views</p>
                    <div v-if="tables.length > 8" class="relative mb-1">
                        <Search class="pointer-events-none absolute top-1/2 left-2 size-3.5 -translate-y-1/2 text-muted-foreground" />
                        <Input v-model="tableSearch" placeholder="Filter tables" class="h-7 pl-7 text-xs" aria-label="Filter tables" />
                    </div>
                    <Link
                        v-for="t in shownTables"
                        :key="t.name"
                        :href="docsHref(tableSection(t.name))"
                        :aria-current="activeTable === t.name ? 'page' : undefined"
                        :class="navClass(activeTable === t.name)"
                    >
                        <component :is="t.type === 'view' ? Eye : Table2" class="size-4 shrink-0" />
                        <span class="truncate font-mono text-xs">{{ t.name }}</span>
                    </Link>
                    <p v-if="!tables.length" class="px-2 py-1 text-xs text-muted-foreground">No tables yet.</p>
                </div>
                <div class="flex flex-col gap-0.5">
                    <p class="px-2 pb-1 label-xs">Products</p>
                    <Link
                        v-for="n in moreNav"
                        :key="n.id"
                        :href="docsHref(n.id)"
                        :aria-current="current === n.id ? 'page' : undefined"
                        :class="navClass(current === n.id)"
                    >
                        <component :is="n.icon" class="size-4 shrink-0" /> {{ n.label }}
                    </Link>
                </div>
                <div class="mt-auto flex flex-col gap-0.5 border-t pt-3">
                    <p class="px-2 pb-1 label-xs">Download</p>
                    <a :href="openapiYaml" :class="navClass(false)" target="_blank" rel="noreferrer">
                        <Download class="size-4 shrink-0" /> openapi.yaml
                    </a>
                    <a :href="openapiJson" :class="navClass(false)" target="_blank" rel="noreferrer">
                        <Download class="size-4 shrink-0" /> openapi.json
                    </a>
                    <a :href="llms_url" :class="navClass(false)" target="_blank" rel="noreferrer">
                        <FileText class="size-4 shrink-0" /> llms.txt
                    </a>
                </div>
            </nav>
        </template>

        <!-- Toolbar -->
        <div class="flex flex-wrap items-center gap-3 border-b bg-background px-4 py-2 sm:px-8">
            <span class="hidden text-xs text-muted-foreground sm:inline">Generated from your live schema</span>
            <div class="ml-auto flex flex-wrap items-center gap-2">
                <div class="flex items-center rounded-md border p-0.5 text-xs" role="group" aria-label="Code language">
                    <button
                        v-for="l in [
                            { id: 'js', label: 'JavaScript' },
                            { id: 'curl', label: 'cURL' },
                        ] as const"
                        :key="l.id"
                        type="button"
                        :aria-pressed="lang === l.id"
                        :class="cn('rounded px-2 py-0.5 text-muted-foreground hover:text-foreground', lang === l.id && 'bg-accent text-foreground')"
                        @click="lang = l.id"
                    >
                        {{ l.label }}
                    </button>
                </div>
                <div class="flex items-center rounded-md border p-0.5 text-xs" role="group" aria-label="Key used in examples">
                    <button
                        v-for="k in [
                            { id: 'anon', label: 'Anon key' },
                            { id: 'service', label: 'Service key' },
                        ] as const"
                        :key="k.id"
                        type="button"
                        :aria-pressed="keyKind === k.id"
                        :class="cn('rounded px-2 py-0.5 text-muted-foreground hover:text-foreground', keyKind === k.id && 'bg-accent text-foreground')"
                        @click="keyKind = k.id"
                    >
                        {{ k.label }}
                    </button>
                </div>
            </div>
        </div>

        <div ref="scroller" class="min-h-0 flex-1 overflow-y-auto">
            <article class="mx-auto flex w-full max-w-3xl flex-col px-4 pt-8 pb-24 sm:px-8 lg:pt-10">
                <!-- Introduction -->
                <template v-if="current === 'introduction'">
                    <header class="flex flex-col gap-3 pb-6">
                        <span class="label-xs">{{ project.name }}</span>
                        <h1 class="text-3xl font-semibold tracking-tight">API reference</h1>
                        <DocText
                            source="Every table gets a REST endpoint, a realtime feed and, when it has an embedding column, vector search. This reference is generated from your schema, so it always matches it."
                        />
                    </header>
                    <DocToc :items="introToc" />

                    <section id="connecting" class="flex scroll-mt-6 flex-col gap-3 pt-10">
                        <h2 class="text-lg font-semibold tracking-tight">Connecting</h2>
                        <DocText source="Install the client from npm or import it from this server. Any HTTP client works too: the REST API follows PostgREST conventions." />
                        <CodeBlock :code="setup" :language="lang === 'js' ? 'typescript' : 'bash'" :title="lang === 'js' ? 'tidepool.ts' : 'Shell'" />
                        <div class="grid gap-3 pt-2 sm:grid-cols-2">
                            <CopyField label="API URL" :value="project.api_url" />
                            <CopyField label="Project ref" :value="project.ref" />
                            <CopyField
                                class="sm:col-span-2"
                                label="Anon key"
                                :value="project.anon_key || 'No anon key'"
                                description="Safe in browsers: it can read rows and subscribe to realtime."
                            />
                        </div>
                    </section>

                    <section id="base-urls" class="flex scroll-mt-6 flex-col gap-3 pt-10">
                        <h2 class="text-lg font-semibold tracking-tight">Base URLs</h2>
                        <DocText source="Each product has its own path, scoped by the project ref. The management API is what the dashboard and agents use for schema changes, SQL and keys." />
                        <dl class="divide-y overflow-hidden rounded-lg border bg-card text-sm">
                            <div v-for="b in baseUrls" :key="b.label" class="grid gap-1 px-4 py-2 sm:grid-cols-[8.5rem_1fr] sm:gap-3">
                                <dt class="text-muted-foreground">{{ b.label }}</dt>
                                <dd class="min-w-0 truncate font-mono text-xs leading-5">{{ b.value }}</dd>
                            </div>
                        </dl>
                    </section>

                    <section id="tables-and-views" class="flex scroll-mt-6 flex-col gap-3 pt-10">
                        <h2 class="text-lg font-semibold tracking-tight">Tables and views</h2>
                        <DocText source="Pick a table for its columns and ready-to-run examples." />
                        <EmptyState
                            v-if="!tables.length"
                            compact
                            :icon="Table2"
                            title="No tables yet"
                            description="Create a table in the Table editor or the SQL editor and its docs appear here."
                        >
                            <Link :href="`/project/${project.ref}/editor`" class="text-sm text-brand-text hover:underline">Open the table editor</Link>
                        </EmptyState>
                        <div v-else class="grid gap-2 sm:grid-cols-2">
                            <Link
                                v-for="t in tables"
                                :key="t.name"
                                :href="docsHref(tableSection(t.name))"
                                class="group flex flex-col gap-1.5 rounded-lg border bg-card px-4 py-3 transition-colors hover:border-border-strong hover:bg-accent/40"
                            >
                                <span class="flex items-center gap-2">
                                    <component :is="t.type === 'view' ? Eye : Table2" class="size-4 text-muted-foreground" />
                                    <span class="truncate font-mono text-sm">{{ t.name }}</span>
                                    <TypeBadge v-if="vectorColumn(t)" :column="vectorColumn(t)!" class="ml-auto" />
                                </span>
                                <span class="text-xs text-muted-foreground">
                                    {{ t.columns.length }} columns · {{ formatNumber(t.row_count) }} rows
                                </span>
                            </Link>
                        </div>
                    </section>

                    <section id="machine-readable-docs" class="flex scroll-mt-6 flex-col gap-3 pt-10">
                        <h2 class="text-lg font-semibold tracking-tight">Machine-readable docs</h2>
                        <DocText source="Import the OpenAPI document into Postman or a code generator, and hand `llms.txt` to an agent." />
                        <div class="grid gap-2 sm:grid-cols-3">
                            <a
                                v-for="d in [
                                    { href: openapiYaml, title: 'openapi.yaml', text: 'OpenAPI 3.1', icon: Download },
                                    { href: openapiJson, title: 'openapi.json', text: 'OpenAPI 3.1 as JSON', icon: Download },
                                    { href: llms_url, title: 'llms.txt', text: 'A compact guide for LLMs', icon: FileText },
                                ]"
                                :key="d.title"
                                :href="d.href"
                                target="_blank"
                                rel="noreferrer"
                                class="group flex flex-col gap-1 rounded-lg border bg-card px-4 py-3 transition-colors hover:border-border-strong hover:bg-accent/40"
                            >
                                <span class="flex items-center gap-2 font-mono text-sm">
                                    <component :is="d.icon" class="size-4 text-muted-foreground group-hover:text-foreground" /> {{ d.title }}
                                </span>
                                <span class="text-xs text-muted-foreground">{{ d.text }}</span>
                            </a>
                        </div>
                    </section>
                </template>

                <!-- Guide sections -->
                <template v-else-if="guide">
                    <header class="flex flex-col gap-3 pb-6">
                        <span class="label-xs">API reference</span>
                        <h1 class="text-3xl font-semibold tracking-tight">{{ guide.title }}</h1>
                        <DocText :source="guide.intro" />
                    </header>
                    <DocToc :items="guide.examples.map((e) => ({ id: e.id, title: e.title }))" />
                    <ExampleBlock v-for="ex in guide.examples" :key="ex.id" :example="ex" :lang="lang" />
                </template>

                <!-- Table -->
                <template v-else-if="table">
                    <header class="flex flex-col gap-3 pb-6">
                        <span class="label-xs">{{ table.type === 'view' ? 'View' : 'Table' }} · {{ formatNumber(table.row_count) }} rows</span>
                        <div class="flex flex-wrap items-baseline gap-x-4 gap-y-1">
                            <h1 class="font-mono text-3xl font-semibold tracking-tight">{{ table.name }}</h1>
                            <Link
                                :href="`/project/${project.ref}/editor/${encodeURIComponent(table.name)}`"
                                class="text-xs text-brand-text hover:underline"
                                >Open in table editor →</Link
                            >
                        </div>
                        <DocText
                            v-if="table.type === 'view'"
                            source="A read-only view: query it like a table. Writes go to the tables it selects from."
                        />
                        <DocText
                            v-else
                            :source="`Served at \`/rest/v1/${project.ref}/${table.name}\`. Reads need \`data:read\`; writes need \`data:write\` and run your before and after hooks.`"
                        />
                    </header>
                    <DocToc :items="tableToc" />

                    <section id="columns" class="flex scroll-mt-6 flex-col gap-3 pt-10">
                        <h2 class="text-lg font-semibold tracking-tight">Columns</h2>
                        <div class="overflow-x-auto rounded-lg border bg-card">
                            <table class="w-full text-sm">
                                <thead class="border-b bg-surface text-xs text-muted-foreground">
                                    <tr>
                                        <th class="px-4 py-2 text-left font-medium">Name</th>
                                        <th class="px-3 py-2 text-left font-medium">Type</th>
                                        <th class="px-3 py-2 text-left font-medium">Required</th>
                                        <th class="px-3 py-2 text-left font-medium">Default</th>
                                        <th class="px-4 py-2 text-left font-medium">Notes</th>
                                    </tr>
                                </thead>
                                <tbody>
                                    <tr v-for="c in table.columns" :key="c.name" class="border-b last:border-0">
                                        <td class="px-4 py-2 font-mono text-xs text-foreground">{{ c.name }}</td>
                                        <td class="px-3 py-2"><TypeBadge :column="c" /></td>
                                        <td class="px-3 py-2 text-xs whitespace-nowrap">
                                            <span v-if="(c.not_null && c.default === null && !c.primary_key) || c.rules?.includes('required')" class="text-foreground">required</span>
                                            <span v-else-if="c.not_null" class="text-muted-foreground">not null</span>
                                            <span v-else class="text-subtle-foreground">nullable</span>
                                        </td>
                                        <td class="max-w-48 truncate px-3 py-2 font-mono text-xs text-muted-foreground" :title="c.default ?? undefined">
                                            {{ c.default ?? '—' }}
                                        </td>
                                        <td class="px-4 py-2">
                                            <div class="flex flex-wrap gap-1">
                                                <span v-if="c.primary_key" class="rounded border border-brand/30 bg-brand/10 px-1 font-mono text-[10px] text-brand-text">PK</span>
                                                <span v-if="c.unique" class="rounded border bg-secondary px-1 font-mono text-[10px] text-muted-foreground">unique</span>
                                                <span
                                                    v-if="c.owner"
                                                    class="rounded border border-brand/30 bg-brand/10 px-1 font-mono text-[10px] text-brand-text"
                                                    title="Set to the signed-in user on insert; clients only see and change their own rows"
                                                    >owner</span
                                                >
                                                <span
                                                    v-if="c.hidden"
                                                    class="rounded border bg-secondary px-1 font-mono text-[10px] text-muted-foreground"
                                                    title="Not returned to anon keys or end-user tokens"
                                                    >hidden</span
                                                >
                                                <span
                                                    v-if="c.read_only"
                                                    class="rounded border bg-secondary px-1 font-mono text-[10px] text-muted-foreground"
                                                    title="Clients can't set it; hooks and the service role can"
                                                    >read-only</span
                                                >
                                                <Link
                                                    v-if="c.references"
                                                    :href="docsHref(tableSection(c.references.table))"
                                                    class="rounded border border-info/30 bg-info/10 px-1 font-mono text-[10px] text-info hover:underline"
                                                    >→ {{ c.references.table }}.{{ c.references.column || 'id' }}</Link
                                                >
                                                <span
                                                    v-for="r in (c.rules ?? []).filter((r) => r !== 'required')"
                                                    :key="r"
                                                    class="rounded border border-brand/25 bg-brand/5 px-1 font-mono text-[10px] text-brand-text"
                                                    title="Validation rule"
                                                    >{{ r }}</span
                                                >
                                                <span v-if="c.kind === 'json'" class="text-[11px] text-muted-foreground">any JSON value</span>
                                                <span v-if="c.kind === 'vector'" class="text-[11px] text-muted-foreground">array of {{ c.dimensions }} numbers</span>
                                                <span v-if="c.kind === 'boolean'" class="text-[11px] text-muted-foreground">true / false</span>
                                                <span v-if="c.kind === 'datetime'" class="text-[11px] text-muted-foreground">ISO 8601</span>
                                            </div>
                                        </td>
                                    </tr>
                                </tbody>
                            </table>
                        </div>
                        <DocText
                            v-if="table.columns.some((c) => c.rules?.length)"
                            source="Green chips are **validation rules**. Every insert and update is checked against them, after before hooks; a failure returns `422` with `code: 'validation_failed'` and the messages per column in `fields` (see [Validation rules](/docs/rest#validation-rules))."
                        />
                        <DocText
                            v-if="table.columns.some((c) => c.owner)"
                            :source="`**owner**: each row belongs to an end user. A signed-in user's insert sets \`${table.columns.find((c) => c.owner)?.name}\` to their id, and they only read, update, delete and get realtime changes of their own rows. The anon key sees none and can't write (401). The service role sees every row.`"
                        />
                        <DocText
                            v-if="table.columns.some((c) => c.hidden || c.read_only)"
                            source="**hidden** columns are never returned to anon keys or signed-in users; only the service role, the dashboard and hooks read them. **read-only** columns can't be set by clients; hooks and the service role fill them in. The examples below leave both out of what clients send, and hidden columns out of what they read."
                        />
                    </section>

                    <ExampleBlock v-for="ex in examples" :key="ex.id" :example="ex" :lang="lang" />
                </template>

                <!-- Unknown -->
                <EmptyState
                    v-else
                    :icon="Table2"
                    :title="`No section called “${current.startsWith(TABLE_PREFIX) ? current.slice(TABLE_PREFIX.length) : current}”`"
                    description="The table may have been renamed or dropped."
                >
                    <Link :href="docsHref()" class="text-sm text-brand-text hover:underline">Back to the introduction</Link>
                </EmptyState>
            </article>
        </div>
    </ProjectLayout>
</template>
