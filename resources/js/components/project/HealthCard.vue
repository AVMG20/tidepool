<script setup lang="ts">
import { AlertTriangle, ArrowRight, CheckCircle2, Clock, Code2, Globe, Webhook } from '@lucide/vue';
import { computed } from 'vue';
import { formatNumber } from '@/lib/format';
import { cn } from '@/lib/utils';
import type { ActivityCounts, ActivitySource, ActivityTotals } from '@/types';

const props = defineProps<{ health: ActivityTotals; logsUrl: string }>();

const sources = computed(() => {
    const h = props.health;
    const rows: { source: ActivitySource; label: string; icon: typeof Globe; counts: ActivityCounts; note?: string }[] =
        [
            { source: 'api', label: 'Client API', icon: Globe, counts: h.api, note: 'failed requests' },
            { source: 'function', label: 'Functions', icon: Code2, counts: h.function },
            { source: 'job', label: 'Jobs', icon: Clock, counts: h.job },
            { source: 'webhook', label: 'Webhooks', icon: Webhook, counts: h.webhook },
        ];
    return rows;
});

const errors = computed(() => sources.value.reduce((n, s) => n + s.counts.error, 0));
const failing = computed(() => errors.value > 0 || props.health.failed_jobs > 0);
const active = computed(
    () => sources.value.some((s) => s.counts.ok + s.counts.error > 0) || props.health.pending_jobs > 0,
);
const headline = computed(() => {
    const h = props.health;
    if (errors.value)
        return `${formatNumber(errors.value)} ${errors.value === 1 ? 'error' : 'errors'} in the last 24 hours`;
    if (h.failed_jobs)
        return `${formatNumber(h.failed_jobs)} failed ${h.failed_jobs === 1 ? 'job needs' : 'jobs need'} attention`;
    return active.value ? 'Everything is working' : 'No activity in the last 24 hours';
});

function href(source: ActivitySource, level?: string) {
    const q = new URLSearchParams({ source });
    if (level) q.set('level', level);
    return `${props.logsUrl}?${q}`;
}
</script>

<template>
    <section aria-labelledby="health-heading" class="flex flex-col rounded-lg border bg-card">
        <div class="flex items-center gap-3 border-b px-4 py-3">
            <AlertTriangle v-if="failing" class="size-4 shrink-0 text-destructive" />
            <CheckCircle2 v-else class="size-4 shrink-0 text-brand-text" />
            <div class="min-w-0 flex-1">
                <h2 id="health-heading" class="text-sm font-medium">{{ headline }}</h2>
                <p class="text-xs text-muted-foreground">
                    Client API errors, function calls, jobs and webhook deliveries.
                </p>
            </div>
            <Link
                :href="errors ? `${logsUrl}?level=error` : logsUrl"
                class="inline-flex shrink-0 items-center gap-1 text-xs text-muted-foreground hover:text-foreground"
            >
                {{ errors ? 'See errors' : 'Logs' }} <ArrowRight class="size-3" />
            </Link>
        </div>
        <ul class="grid grid-cols-2 divide-x divide-y sm:grid-cols-4 sm:divide-y-0">
            <li v-for="s in sources" :key="s.source">
                <Link
                    :href="href(s.source, s.counts.error ? 'error' : undefined)"
                    class="flex h-full flex-col gap-1.5 p-4 hover:bg-accent/40"
                >
                    <span class="flex items-center gap-1.5 text-xs text-muted-foreground">
                        <component :is="s.icon" class="size-3.5" /> {{ s.label }}
                    </span>
                    <span class="flex items-baseline gap-3 text-sm tabular-nums">
                        <span v-if="s.source !== 'api'" class="flex items-center gap-1.5">
                            <span class="size-1.5 rounded-full bg-brand" aria-hidden="true" />
                            {{ formatNumber(s.counts.ok) }} <span class="text-xs text-muted-foreground">ok</span>
                        </span>
                        <span
                            :class="
                                cn(
                                    'flex items-center gap-1.5',
                                    s.counts.error ? 'text-destructive' : 'text-muted-foreground',
                                )
                            "
                        >
                            <span
                                :class="
                                    cn('size-1.5 rounded-full', s.counts.error ? 'bg-destructive' : 'bg-border-strong')
                                "
                                aria-hidden="true"
                            />
                            {{ formatNumber(s.counts.error) }} <span class="text-xs">{{ s.note ?? 'failed' }}</span>
                        </span>
                    </span>
                    <span
                        v-if="s.source === 'job' && (health.pending_jobs || health.failed_jobs)"
                        class="text-[11px] text-muted-foreground"
                    >
                        Queue: {{ formatNumber(health.pending_jobs) }} pending<template v-if="health.failed_jobs"
                            >,
                            <span class="text-destructive"
                                >{{ formatNumber(health.failed_jobs) }} gave up</span
                            ></template
                        >
                    </span>
                </Link>
            </li>
        </ul>
    </section>
</template>
