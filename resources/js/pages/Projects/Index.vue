<script setup lang="ts">
import { usePage } from '@inertiajs/vue3';
import { Database, FolderKanban, HardDrive, Plus, Search } from '@lucide/vue';
import { computed, onMounted, ref } from 'vue';
import UsageBar from '@/components/admin/UsageBar.vue';
import EmptyState from '@/components/EmptyState.vue';
import PageHeader from '@/components/PageHeader.vue';
import NewProjectDialog from '@/components/project/NewProjectDialog.vue';
import ServiceKeyDialog from '@/components/project/ServiceKeyDialog.vue';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import AppLayout from '@/layouts/AppLayout.vue';
import { formatBytes, pluralize, timeAgo } from '@/lib/format';
import type { SharedProps, Usage } from '@/types';

interface ProjectCard {
    ref: string;
    name: string;
    created_at: string;
    tables: number;
    size_bytes: number;
}

const props = defineProps<{ projects: ProjectCard[]; usage?: Usage | null }>();

const page = usePage<SharedProps>();
const usage = computed<Usage | null>(() => props.usage ?? page.props.auth?.user?.usage ?? null);
const storageRatio = computed(() =>
    usage.value && usage.value.quota_bytes > 0 ? usage.value.bytes / usage.value.quota_bytes : 0,
);
const atProjectCap = computed(
    () => !!usage.value && usage.value.max_projects > 0 && usage.value.projects >= usage.value.max_projects,
);
const creating = ref(false);
const query = ref('');

const filtered = computed(() => {
    const q = query.value.trim().toLowerCase();
    if (!q) return props.projects;
    return props.projects.filter((p) => p.name.toLowerCase().includes(q) || p.ref.includes(q));
});

onMounted(() => {
    if (new URLSearchParams(page.url.split('?')[1] ?? '').has('new')) creating.value = true;
});
</script>

<template>
    <AppLayout title="Projects">
        <PageHeader title="Projects" description="Every project is one Turso database with its own APIs, keys and MCP server.">
            <Button @click="creating = true"><Plus /> New project</Button>
        </PageHeader>

        <section
            v-if="usage"
            aria-label="Your usage"
            class="grid gap-4 rounded-xl border bg-card p-4 sm:grid-cols-[1fr_1fr_auto] sm:items-center"
        >
            <div class="flex flex-col gap-1.5">
                <div class="flex items-baseline justify-between gap-2 text-xs">
                    <span class="flex items-center gap-1.5 text-muted-foreground"><HardDrive class="size-3.5" /> Storage</span>
                    <span
                        :class="[
                            'tabular-nums',
                            storageRatio >= 1 ? 'text-destructive' : storageRatio >= 0.8 ? 'text-warning' : 'text-foreground',
                        ]"
                        >{{ formatBytes(usage.bytes) }} of {{ formatBytes(usage.quota_bytes) }}</span
                    >
                </div>
                <UsageBar :value="usage.bytes" :max="usage.quota_bytes" label="Storage used" />
            </div>
            <div class="flex flex-col gap-1.5">
                <div class="flex items-baseline justify-between gap-2 text-xs">
                    <span class="flex items-center gap-1.5 text-muted-foreground"><Database class="size-3.5" /> Projects</span>
                    <span :class="['tabular-nums', atProjectCap ? 'text-warning' : 'text-foreground']"
                        >{{ usage.projects }} of {{ usage.max_projects }}</span
                    >
                </div>
                <UsageBar :value="usage.projects" :max="usage.max_projects" label="Projects used" />
            </div>
            <p class="text-xs text-muted-foreground sm:max-w-[16rem]">
                <template v-if="storageRatio >= 1">
                    <span class="font-medium text-destructive">Over quota.</span> Uploads and row writes are refused until you
                    free up space.
                </template>
                <template v-else-if="storageRatio >= 0.8">
                    <span class="font-medium text-warning">Almost full.</span> Writes stop at the quota; ask an admin for more.
                </template>
                <template v-else-if="atProjectCap">You've reached your project limit.</template>
                <template v-else>Storage counts database files and stored objects.</template>
            </p>
        </section>

        <div v-if="projects.length > 3" class="relative max-w-xs">
            <Search class="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input v-model="query" placeholder="Search projects" aria-label="Search projects" class="pl-8" />
        </div>

        <EmptyState
            v-if="projects.length === 0"
            :icon="FolderKanban"
            title="No projects yet"
            description="Create your first project to get a database, REST API, realtime, storage and an MCP endpoint for your agents."
        >
            <Button @click="creating = true"><Plus /> Create a project</Button>
        </EmptyState>

        <div v-else class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            <Link
                v-for="p in filtered"
                :key="p.ref"
                :href="`/project/${p.ref}`"
                class="group flex flex-col gap-4 rounded-lg border bg-card p-4 transition-colors hover:border-border-strong hover:bg-accent/40 focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:outline-none"
            >
                <div class="flex items-start justify-between gap-3">
                    <div class="min-w-0">
                        <h2 class="truncate text-sm font-medium text-foreground">{{ p.name }}</h2>
                        <p class="truncate font-mono text-[11px] text-muted-foreground">{{ p.ref }}</p>
                    </div>
                    <div
                        class="flex size-8 shrink-0 items-center justify-center rounded-md border bg-surface-2 text-muted-foreground group-hover:text-brand-text"
                    >
                        <Database class="size-4" />
                    </div>
                </div>
                <div class="mt-auto flex items-center gap-3 text-xs text-muted-foreground">
                    <span>{{ pluralize(p.tables, 'table') }}</span>
                    <span aria-hidden="true" class="text-subtle-foreground">·</span>
                    <span>{{ formatBytes(p.size_bytes) }}</span>
                    <span class="ml-auto">Created {{ timeAgo(p.created_at) }}</span>
                </div>
            </Link>
            <button
                type="button"
                class="flex min-h-[7.5rem] flex-col items-center justify-center gap-2 rounded-lg border border-dashed text-sm text-muted-foreground transition-colors hover:border-border-strong hover:text-foreground"
                @click="creating = true"
            >
                <Plus class="size-4" />
                New project
            </button>
        </div>
        <p v-if="projects.length && filtered.length === 0" class="text-sm text-muted-foreground">
            No projects match “{{ query }}”.
        </p>

        <NewProjectDialog v-model:open="creating" />
        <ServiceKeyDialog />
    </AppLayout>
</template>
