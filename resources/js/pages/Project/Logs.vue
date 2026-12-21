<script setup lang="ts">
import { router, usePage } from '@inertiajs/vue3';
import { useDocumentVisibility, useIntervalFn } from '@vueuse/core';
import { ArrowRight, ChevronRight, Clock, Code2, Globe, Loader2, RefreshCw, ScrollText, Webhook } from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import EmptyState from '@/components/EmptyState.vue';
import ActivityChart from '@/components/project/ActivityChart.vue';
import PageHeader from '@/components/PageHeader.vue';
import { Button } from '@/components/ui/button';
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group';
import { useApi } from '@/composables/useApi';
import ProjectLayout from '@/layouts/ProjectLayout.vue';
import { formatDate, formatDuration } from '@/lib/format';
import { cn } from '@/lib/utils';
import type { ActivityEntry, ActivitySource, ProjectProps } from '@/types';

const props = defineProps<{ entries: ActivityEntry[]; source: string; level: string }>();

const PAGE = 50;
const SOURCES: { value: 'all' | ActivitySource; label: string }[] = [
    { value: 'all', label: 'All' },
    { value: 'api', label: 'API' },
    { value: 'function', label: 'Functions' },
    { value: 'job', label: 'Jobs' },
    { value: 'webhook', label: 'Webhooks' },
];
const LEVELS = [
    { value: 'all', label: 'All' },
    { value: 'error', label: 'Errors' },
    { value: 'ok', label: 'OK' },
];
const SOURCE_INFO: Record<ActivitySource, { label: string; icon: typeof Globe }> = {
    api: { label: 'API', icon: Globe },
    function: { label: 'Function', icon: Code2 },
    job: { label: 'Job', icon: Clock },
    webhook: { label: 'Webhook', icon: Webhook },
};

const page = usePage<ProjectProps>();
const api = useApi();
const entries = ref<ActivityEntry[]>([...(props.entries ?? [])]);
const source = ref(props.source ?? '');
const level = ref(props.level ?? '');
const open = ref<Set<string>>(new Set());
const loadingMore = ref(false);
const refreshing = ref(false);
const more = ref((props.entries ?? []).length >= PAGE);
const visibility = useDocumentVisibility();
const chart = ref<InstanceType<typeof ActivityChart> | null>(null);

watch(
    () => props.entries,
    (next) => {
        entries.value = [...(next ?? [])];
        more.value = (next ?? []).length >= PAGE;
    },
);

/** Toggle groups use "all" for no filter; the API uses "". */
const choice = (v: unknown) => (typeof v === 'string' && v !== 'all' ? v : '');

function filter() {
    router.get(
        `/project/${page.props.project.ref}/logs`,
        { source: source.value || undefined, level: level.value || undefined },
        { preserveState: true, preserveScroll: true, replace: true, only: ['entries', 'source', 'level'] },
    );
}

function query(extra: Record<string, string | number> = {}) {
    return { source: source.value, level: level.value, limit: PAGE, ...extra };
}

/** Whether a response for q still matches the filter shown, which may have changed while it loaded. */
const current = (q: { source: string; level: string }) => q.source === source.value && q.level === level.value;

async function refresh() {
    refreshing.value = true;
    void chart.value?.refresh();
    const q = query();
    const res = await api.get<ActivityEntry[]>('/logs', { query: q });
    refreshing.value = false;
    if (res.error || !current(q)) return;
    const known = new Set(entries.value.map((e) => e.id));
    const fresh = res.data.filter((e) => !known.has(e.id));
    if (fresh.length) entries.value = [...fresh, ...entries.value];
}

async function loadMore() {
    const last = entries.value.at(-1);
    if (!last) return;
    loadingMore.value = true;
    const q = query({ before: last.id });
    const res = await api.get<ActivityEntry[]>('/logs', { query: q });
    loadingMore.value = false;
    if (res.error || !current(q)) return;
    entries.value = [...entries.value, ...res.data];
    more.value = res.data.length >= PAGE;
}

const { pause, resume } = useIntervalFn(refresh, 10000, { immediate: false });
watch(
    () => visibility.value === 'visible',
    (on) => (on ? resume() : pause()),
    { immediate: true },
);

function toggle(id: string) {
    const next = new Set(open.value);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    open.value = next;
}

function time(at: string) {
    const d = new Date(at);
    return Number.isNaN(d.getTime()) ? at : d.toLocaleTimeString('en-GB', { hour12: false });
}

/** Groups entries under a heading per day. */
const days = computed(() => {
    const out: { day: string; entries: ActivityEntry[] }[] = [];
    for (const e of entries.value) {
        const day = new Date(e.at).toLocaleDateString('en-US', { weekday: 'short', month: 'short', day: 'numeric' });
        const last = out.at(-1);
        if (last?.day === day) last.entries.push(e);
        else out.push({ day, entries: [e] });
    }
    return out;
});

const errorCount = computed(() => entries.value.filter((e) => e.level === 'error').length);
</script>

<template>
    <ProjectLayout title="Logs" width="wide">
        <PageHeader
            title="Logs"
            description="What ran and what failed: client API errors, function calls, jobs and schedules, and webhook deliveries."
        />

        <div class="flex flex-wrap items-center gap-3">
            <ToggleGroup
                :model-value="source || 'all'"
                type="single"
                variant="outline"
                size="sm"
                aria-label="Source"
                @update:model-value="(v) => ((source = choice(v)), filter())"
            >
                <ToggleGroupItem v-for="s in SOURCES" :key="s.value" :value="s.value" class="px-3 text-xs">{{
                    s.label
                }}</ToggleGroupItem>
            </ToggleGroup>
            <ToggleGroup
                :model-value="level || 'all'"
                type="single"
                variant="outline"
                size="sm"
                aria-label="Level"
                @update:model-value="(v) => ((level = choice(v)), filter())"
            >
                <ToggleGroupItem v-for="l in LEVELS" :key="l.value" :value="l.value" class="px-3 text-xs">{{
                    l.label
                }}</ToggleGroupItem>
            </ToggleGroup>
            <div class="ml-auto flex items-center gap-2 text-xs text-muted-foreground">
                <span v-if="entries.length && !level" :class="errorCount ? 'text-destructive' : 'text-brand-text'">
                    {{ errorCount ? `${errorCount} of ${entries.length} failed` : 'All OK' }}
                </span>
                <span
                    :class="
                        cn(
                            'size-1.5 rounded-full',
                            visibility === 'visible' ? 'animate-pulse bg-brand' : 'bg-subtle-foreground',
                        )
                    "
                    aria-hidden="true"
                />
                <span>Live</span>
                <Button variant="ghost" size="icon-sm" aria-label="Refresh" :disabled="refreshing" @click="refresh">
                    <RefreshCw :class="refreshing && 'animate-spin'" />
                </Button>
            </div>
        </div>

        <ActivityChart ref="chart" :source="source" :level="level" />

        <EmptyState
            v-if="!entries.length"
            :icon="ScrollText"
            :title="level === 'error' ? 'No errors' : 'Nothing logged yet'"
            :description="
                level === 'error'
                    ? 'No client request, function, job or webhook has failed lately.'
                    : 'Function calls, jobs, webhook deliveries and failed client API requests show up here as they happen.'
            "
        />

        <div v-else class="flex flex-col gap-4">
            <section v-for="d in days" :key="d.day" class="flex flex-col gap-1.5" :aria-label="d.day">
                <h2 class="label-xs">{{ d.day }}</h2>
                <ul class="divide-y overflow-hidden rounded-lg border bg-card">
                    <li v-for="e in d.entries" :key="e.id">
                        <button
                            type="button"
                            class="flex w-full items-center gap-3 px-3 py-2 text-left hover:bg-accent/40"
                            :aria-expanded="open.has(e.id)"
                            @click="toggle(e.id)"
                        >
                            <span
                                :class="
                                    cn(
                                        'size-2 shrink-0 rounded-full',
                                        e.level === 'error' ? 'bg-destructive' : 'bg-brand',
                                    )
                                "
                                :aria-label="e.level === 'error' ? 'Error' : 'OK'"
                            />
                            <span
                                class="w-16 shrink-0 font-mono text-[11px] text-subtle-foreground tabular-nums"
                                :title="formatDate(e.at)"
                                >{{ time(e.at) }}</span
                            >
                            <span
                                class="hidden w-24 shrink-0 items-center gap-1.5 text-xs text-muted-foreground sm:flex"
                            >
                                <component :is="SOURCE_INFO[e.source]?.icon ?? Globe" class="size-3.5" />
                                {{ SOURCE_INFO[e.source]?.label ?? e.source }}
                            </span>
                            <span class="min-w-0 flex-1 truncate font-mono text-xs text-foreground">{{ e.title }}</span>
                            <span
                                v-if="e.level === 'error' && e.detail"
                                class="hidden max-w-[40%] truncate text-xs text-destructive md:inline"
                                >{{ e.detail }}</span
                            >
                            <span
                                v-if="e.status"
                                :class="
                                    cn(
                                        'shrink-0 font-mono text-[11px]',
                                        e.status >= 500
                                            ? 'text-destructive'
                                            : e.status >= 400
                                              ? 'text-warning'
                                              : 'text-muted-foreground',
                                    )
                                "
                                >{{ e.status }}</span
                            >
                            <span
                                v-if="e.duration_ms"
                                class="hidden w-16 shrink-0 text-right font-mono text-[11px] text-subtle-foreground sm:inline"
                                >{{ formatDuration(e.duration_ms) }}</span
                            >
                            <ChevronRight
                                :class="
                                    cn(
                                        'size-3.5 shrink-0 text-subtle-foreground transition-transform',
                                        open.has(e.id) && 'rotate-90',
                                    )
                                "
                            />
                        </button>
                        <div
                            v-if="open.has(e.id)"
                            class="flex flex-col gap-2 border-t bg-surface-2/50 px-3 py-3 sm:pl-[7.25rem]"
                        >
                            <pre
                                v-if="e.detail"
                                :class="
                                    cn(
                                        'font-mono text-xs break-words whitespace-pre-wrap',
                                        e.level === 'error' ? 'text-destructive' : 'text-foreground/90',
                                    )
                                "
                                >{{ e.detail }}</pre>
                            <dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-xs">
                                <dt class="text-muted-foreground">When</dt>
                                <dd>{{ formatDate(e.at) }}</dd>
                                <template v-if="e.function">
                                    <dt class="text-muted-foreground">Function</dt>
                                    <dd class="font-mono">{{ e.function }}</dd>
                                </template>
                                <template v-if="e.trigger">
                                    <dt class="text-muted-foreground">
                                        {{ e.source === 'api' ? 'API' : e.source === 'webhook' ? 'Event' : 'Trigger' }}
                                    </dt>
                                    <dd class="font-mono">{{ e.trigger }}</dd>
                                </template>
                                <template v-if="e.status">
                                    <dt class="text-muted-foreground">Status</dt>
                                    <dd class="font-mono">{{ e.status }}</dd>
                                </template>
                                <template v-if="e.duration_ms">
                                    <dt class="text-muted-foreground">Duration</dt>
                                    <dd class="font-mono">{{ formatDuration(e.duration_ms) }}</dd>
                                </template>
                            </dl>
                            <Link
                                v-if="e.link"
                                :href="e.link"
                                class="inline-flex items-center gap-1 self-start text-xs text-brand-text hover:underline"
                            >
                                {{ e.source === 'webhook' ? 'Open webhooks' : 'Open function' }}
                                <ArrowRight class="size-3" />
                            </Link>
                        </div>
                    </li>
                </ul>
            </section>

            <Button
                v-if="more"
                variant="outline"
                size="sm"
                class="self-center"
                :disabled="loadingMore"
                @click="loadMore"
            >
                <Loader2 v-if="loadingMore" class="animate-spin" /> Load older entries
            </Button>
        </div>
    </ProjectLayout>
</template>
