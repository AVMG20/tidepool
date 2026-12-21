<script setup lang="ts">
import { VisAxis, VisStackedBar, VisXYContainer } from '@unovis/vue';
import { useElementSize } from '@vueuse/core';
import { computed, ref, watch } from 'vue';
import {
    ChartContainer,
    ChartCrosshair,
    ChartTooltip,
    ChartTooltipContent,
    componentToString,
} from '@/components/ui/chart';
import type { ChartConfig } from '@/components/ui/chart';
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group';
import { useApi } from '@/composables/useApi';

const props = defineProps<{ source: string; level: string }>();

type Counts = { ok: number; error: number };
type Bucket = { at: string; api: Counts; function: Counts; job: Counts; webhook: Counts };
type Stats = { range: string; bucket_seconds: number; buckets: Bucket[] };
type Range = '1h' | '24h' | '7d';
type View = 'source' | 'status';

const RANGES: Range[] = ['1h', '24h', '7d'];

// Fixed slot per entity (categorical slots 1-4), so a filter never repaints
// the series that stay; status uses blue for OK against the critical red.
const BY_SOURCE = {
    function: { label: 'Functions', theme: { light: '#257de0', dark: '#338ced' } },
    job: { label: 'Jobs', theme: { light: '#f47230', dark: '#e76624' } },
    webhook: { label: 'Webhooks', theme: { light: '#00b894', dark: '#00a888' } },
    api: { label: 'API errors', theme: { light: '#f2a600', dark: '#d28e05' } },
} satisfies ChartConfig;
const BY_STATUS = {
    ok: { label: 'OK', theme: { light: '#257de0', dark: '#338ced' } },
    error: { label: 'Errors', theme: { light: '#dc3c3d', dark: '#dc3c3d' } },
} satisfies ChartConfig;
type SourceKey = keyof typeof BY_SOURCE;
type StatusKey = keyof typeof BY_STATUS;

const api = useApi();
const range = ref<Range>('24h');
const view = ref<View>('source');
const stats = ref<Stats | null>(null);
const loading = ref(false);
const plot = ref<HTMLElement | null>(null);
const { width } = useElementSize(plot);

// Only the latest request may set the stats, so a slow one for an older
// range or filter can't overwrite them.
let latest = 0;
async function refresh() {
    const seq = ++latest;
    loading.value = true;
    const res = await api.get<Stats>('/logs/stats', {
        query: { range: range.value, source: props.source, level: props.level },
    });
    if (seq !== latest) return;
    loading.value = false;
    if (!res.error) stats.value = res.data;
}

watch([range, () => props.source, () => props.level], refresh, { immediate: true });
defineExpose({ refresh });

const sourceKeys = computed<SourceKey[]>(() => {
    const all: SourceKey[] = ['function', 'job', 'webhook', 'api'];
    return all.filter((k) => (!props.source || props.source === k) && !(k === 'api' && props.level === 'ok'));
});
const statusKeys = computed<StatusKey[]>(() =>
    (['ok', 'error'] as const).filter((k) => !props.level || props.level === k),
);
const keys = computed<string[]>(() => (view.value === 'source' ? sourceKeys.value : statusKeys.value));
const config = computed<ChartConfig>(() => (view.value === 'source' ? BY_SOURCE : BY_STATUS));

type Row = { i: number; at: number } & Record<string, number>;

const rows = computed<Row[]>(() =>
    (stats.value?.buckets ?? []).map((b, i) => {
        const at = new Date(b.at).getTime();
        const sources = ['function', 'job', 'webhook', 'api'] as const;
        if (view.value === 'source') {
            const row: Row = { i, at };
            for (const k of sourceKeys.value) row[k] = b[k].ok + b[k].error;
            return row;
        }
        const row: Row = { i, at };
        if (statusKeys.value.includes('ok')) row.ok = sources.reduce((n, k) => n + b[k].ok, 0);
        if (statusKeys.value.includes('error')) row.error = sources.reduce((n, k) => n + b[k].error, 0);
        return row;
    }),
);

const totals = computed(() => {
    const bySeries: Record<string, number> = {};
    let total = 0;
    let errors = 0;
    for (const b of stats.value?.buckets ?? []) {
        for (const k of ['function', 'job', 'webhook', 'api'] as const) {
            total += b[k].ok + b[k].error;
            errors += b[k].error;
        }
    }
    for (const r of rows.value) for (const k of keys.value) bySeries[k] = (bySeries[k] ?? 0) + (r[k] ?? 0);
    return { total, errors, rate: total ? errors / total : 0, bySeries };
});

/** A y scale of whole counts: 0 to a round top with three gridlines. */
const yScale = computed(() => {
    const max = Math.max(0, ...rows.value.map((r) => keys.value.reduce((n, k) => n + (r[k] ?? 0), 0)));
    const step = niceStep(Math.max(max, 3) / 3);
    const top = Math.ceil(Math.max(max, 1) / step) * step;
    const ticks: number[] = [];
    for (let v = 0; v <= top; v += step) ticks.push(v);
    return { top, ticks };
});

function niceStep(raw: number) {
    const pow = 10 ** Math.floor(Math.log10(raw));
    for (const m of [1, 2, 5, 10]) if (m * pow >= raw) return Math.max(1, m * pow);
    return Math.max(1, 10 * pow);
}

const MINUTE = 60_000;
const TICK_STEPS = [5, 10, 15, 30, 60, 120, 180, 360, 720, 1440, 2880].map((m) => m * MINUTE);

/** Ticks on round local times (every 10 minutes, 6 hours, a day…), as many as fit. */
const xTicks = computed(() => {
    const count = width.value < 420 ? 3 : width.value < 720 ? 5 : 7;
    const local = (at: number) => at - new Date(at).getTimezoneOffset() * MINUTE;
    for (const step of TICK_STEPS) {
        const ticks = rows.value.filter((r) => local(r.at) % step === 0).map((r) => r.i);
        if (ticks.length && ticks.length <= count) return ticks;
    }
    return rows.value.length ? [0] : [];
});

function tickLabel(i: number) {
    const at = rows.value[Math.round(i)]?.at;
    if (at === undefined) return '';
    const d = new Date(at);
    if (range.value === '7d' && d.getHours() + d.getMinutes() === 0) {
        return d.toLocaleDateString('en-US', { weekday: 'short', day: 'numeric' });
    }
    return d.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' });
}

function bucketLabel(x: number | Date) {
    const row = rows.value[Math.round(Number(x))];
    if (!row || !stats.value) return '';
    const from = new Date(row.at);
    const to = new Date(row.at + stats.value.bucket_seconds * 1000);
    const hm = (d: Date) => d.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' });
    const day = (d: Date) => d.toLocaleDateString('en-US', { weekday: 'short', month: 'short', day: 'numeric' });
    if (range.value === '1h') return `${hm(from)}–${hm(to)}`;
    return from.toDateString() === to.toDateString() || to.getHours() + to.getMinutes() === 0
        ? `${day(from)}, ${hm(from)}–${hm(to)}`
        : `${day(from)} ${hm(from)} – ${day(to)} ${hm(to)}`;
}

/** The tooltip keys each series with its themed color variable. */
function keyed(config: ChartConfig): ChartConfig {
    return Object.fromEntries(
        Object.entries(config).map(([k, v]) => [k, { label: v.label, color: `var(--color-${k})` }]),
    );
}

const tooltips = {
    source: componentToString(keyed(BY_SOURCE), ChartTooltipContent, {
        labelFormatter: bucketLabel,
        indicator: 'line',
    }),
    status: componentToString(keyed(BY_STATUS), ChartTooltipContent, {
        labelFormatter: bucketLabel,
        indicator: 'line',
    }),
};

const ys = computed(() => keys.value.map((k) => (d: Row) => d[k] ?? 0));
const colors = computed(() => keys.value.map((k) => `var(--color-${k})`));

const number = new Intl.NumberFormat('en-US');
const percent = new Intl.NumberFormat('en-US', { style: 'percent', maximumFractionDigits: 1 });
const rangeLabel = computed(() => ({ '1h': 'last hour', '24h': 'last 24 hours', '7d': 'last 7 days' })[range.value]);
</script>

<template>
    <section class="flex flex-col gap-3 rounded-lg border bg-card p-4" aria-label="Activity over time">
        <div class="flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
            <dl class="flex flex-wrap gap-x-6 gap-y-2">
                <div class="flex flex-col gap-0.5">
                    <dt class="label-xs">Total</dt>
                    <dd class="text-lg font-semibold tabular-nums">{{ number.format(totals.total) }}</dd>
                </div>
                <div class="flex flex-col gap-0.5">
                    <dt class="label-xs">Errors</dt>
                    <dd class="text-lg font-semibold tabular-nums" :class="{ 'text-destructive': totals.errors > 0 }">
                        {{ number.format(totals.errors) }}
                    </dd>
                </div>
                <div class="flex flex-col gap-0.5">
                    <dt class="label-xs">Error rate</dt>
                    <dd class="text-lg font-semibold tabular-nums">
                        {{ totals.total ? percent.format(totals.rate) : '–' }}
                    </dd>
                </div>
            </dl>
            <div class="flex flex-wrap items-center gap-2">
                <ToggleGroup
                    :model-value="view"
                    type="single"
                    variant="outline"
                    size="sm"
                    aria-label="Break down by"
                    @update:model-value="(v) => v && (view = v as View)"
                >
                    <ToggleGroupItem value="source" class="px-2.5 text-xs">By source</ToggleGroupItem>
                    <ToggleGroupItem value="status" class="px-2.5 text-xs">By status</ToggleGroupItem>
                </ToggleGroup>
                <ToggleGroup
                    :model-value="range"
                    type="single"
                    variant="outline"
                    size="sm"
                    aria-label="Time range"
                    @update:model-value="(v) => v && (range = v as Range)"
                >
                    <ToggleGroupItem v-for="r in RANGES" :key="r" :value="r" class="px-2.5 text-xs">{{
                        r
                    }}</ToggleGroupItem>
                </ToggleGroup>
            </div>
        </div>

        <ChartContainer :config="config" cursor class="aspect-auto h-auto justify-start gap-3">
            <div ref="plot" :class="['relative h-36 transition-opacity sm:h-44', loading && stats && 'opacity-60']">
                <VisXYContainer
                    :data="rows"
                    :y-domain="[0, yScale.top]"
                    :x-domain="[-0.5, Math.max(rows.length - 0.5, 0.5)]"
                    :margin="{ left: 4, right: 4 }"
                    :duration="300"
                >
                    <VisStackedBar
                        :x="(d: Row) => d.i"
                        :y="ys"
                        :color="(_: Row, i: number) => colors[i]"
                        :rounded-corners="2"
                        :bar-padding="0.2"
                    />
                    <VisAxis
                        type="x"
                        :tick-values="xTicks"
                        :tick-format="(i: number | Date) => tickLabel(Number(i))"
                        :grid-line="false"
                        :tick-line="false"
                    />
                    <VisAxis
                        type="y"
                        :tick-values="yScale.ticks"
                        :tick-format="(v: number | Date) => number.format(Number(v))"
                        :tick-line="false"
                        :domain-line="false"
                    />
                    <ChartTooltip />
                    <ChartCrosshair :template="tooltips[view]" />
                </VisXYContainer>
                <p
                    v-if="stats && !totals.total"
                    class="pointer-events-none absolute inset-0 flex items-center justify-center pb-6 text-xs text-muted-foreground"
                >
                    Nothing in the {{ rangeLabel }}
                </p>
            </div>

            <ul class="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground" aria-label="Legend">
                <li v-for="k in keys" :key="k" class="flex items-center gap-1.5">
                    <span
                        class="size-2.5 rounded-[3px]"
                        :style="{ backgroundColor: `var(--color-${k})` }"
                        aria-hidden="true"
                    />
                    <span>{{ config[k]?.label }}</span>
                    <span class="font-medium text-foreground tabular-nums">{{
                        number.format(totals.bySeries[k] ?? 0)
                    }}</span>
                </li>
                <li v-if="view === 'source' && !source" class="text-subtle-foreground">
                    Only failed API requests are logged
                </li>
            </ul>
        </ChartContainer>
    </section>
</template>

<style scoped>
section :deep([data-slot='chart']) {
    --vis-axis-grid-color: var(--border);
    --vis-axis-domain-color: var(--border);
    --vis-axis-tick-label-font-size: 11px;
    --vis-crosshair-line-stroke-color: var(--subtle-foreground);
    --vis-stacked-bar-stroke-color: var(--card);
    --vis-stacked-bar-stroke-width: 1px;
    --vis-stacked-bar-hover-stroke-color: var(--foreground);
    --vis-stacked-bar-hover-stroke-width: 1px;
}

/* Crosshair dots sit on lines; on stacked bars they would float at zero. */
section :deep([data-vis-xy-container] circle) {
    display: none;
}
</style>
