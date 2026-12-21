<script setup lang="ts">
import { useDocumentVisibility, useIntervalFn } from '@vueuse/core';
import { Eraser, Pause, Play, RefreshCw } from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import { Button } from '@/components/ui/button';
import { useApi } from '@/composables/useApi';
import { formatDuration } from '@/lib/format';
import { cn } from '@/lib/utils';
import type { FunctionLog } from '@/types';

const props = defineProps<{ slug: string; initial: FunctionLog[]; active: boolean }>();

const api = useApi();
const logs = ref<FunctionLog[]>([...(props.initial ?? [])]);
const paused = ref(false);
const clearedAfter = ref(0);
const loading = ref(false);
const error = ref<string | null>(null);
const visibility = useDocumentVisibility();

async function refresh() {
    loading.value = true;
    const res = await api.get<FunctionLog[] | { logs: FunctionLog[] }>(`/functions/${encodeURIComponent(props.slug)}/logs`, {
        query: { limit: 200 },
    });
    loading.value = false;
    if (res.error) {
        error.value = res.error.message;
        return;
    }
    error.value = null;
    logs.value = Array.isArray(res.data) ? res.data : (res.data?.logs ?? []);
}

const { pause, resume } = useIntervalFn(refresh, 3000, { immediate: false });
const polling = computed(() => props.active && !paused.value && visibility.value === 'visible');
watch(
    polling,
    (on) => {
        if (on) {
            void refresh();
            resume();
        } else pause();
    },
    { immediate: true },
);

const shown = computed(() => logs.value.filter((l) => l.id > clearedAfter.value));

function clearView() {
    clearedAfter.value = Math.max(0, ...logs.value.map((l) => l.id));
}

function levelClass(level: string) {
    switch (level) {
        case 'error':
            return 'text-destructive';
        case 'warn':
        case 'warning':
            return 'text-warning';
        case 'debug':
            return 'text-subtle-foreground';
        default:
            return 'text-info';
    }
}

function statusClass(status: number) {
    if (!status) return 'text-subtle-foreground';
    if (status >= 500) return 'text-destructive';
    if (status >= 400) return 'text-warning';
    return 'text-brand-text';
}

function time(v: string) {
    const d = new Date(v);
    return Number.isNaN(d.getTime()) ? v : d.toLocaleTimeString('en-GB', { hour12: false });
}

defineExpose({ refresh });
</script>

<template>
    <div class="flex h-full min-h-0 flex-col">
        <div class="flex h-10 shrink-0 items-center gap-2 border-b px-3">
            <span
                :class="cn('size-1.5 rounded-full', polling ? 'animate-pulse bg-brand' : 'bg-subtle-foreground')"
                aria-hidden="true"
            />
            <span class="text-xs text-muted-foreground">{{ polling ? 'Live, every 3s' : 'Paused' }}</span>
            <div class="ml-auto flex items-center gap-1">
                <Button variant="ghost" size="icon-sm" :aria-label="paused ? 'Resume' : 'Pause'" @click="paused = !paused">
                    <Play v-if="paused" /><Pause v-else />
                </Button>
                <Button variant="ghost" size="icon-sm" aria-label="Refresh now" :disabled="loading" @click="refresh">
                    <RefreshCw :class="loading && 'animate-spin'" />
                </Button>
                <Button variant="ghost" size="icon-sm" aria-label="Clear view" title="Hide the lines shown so far" @click="clearView">
                    <Eraser />
                </Button>
            </div>
        </div>
        <p v-if="error" class="border-b bg-destructive/5 px-3 py-1.5 text-xs text-destructive">{{ error }}</p>
        <div class="min-h-0 flex-1 overflow-y-auto font-mono text-[11.5px] leading-5" role="log" aria-live="polite">
            <p v-if="!shown.length" class="px-4 py-10 text-center font-sans text-xs text-muted-foreground">
                No log lines yet. Invoke the function from the Test tab, or call it over HTTP; output from
                <code class="font-mono">ctx.Log</code> shows up here.
            </p>
            <div
                v-for="l in shown"
                :key="l.id"
                class="grid grid-cols-[auto_auto_1fr] gap-x-2 border-b border-border/60 px-3 py-1 hover:bg-accent/30"
            >
                <span class="text-subtle-foreground tabular-nums" :title="l.created_at">{{ time(l.created_at) }}</span>
                <span :class="cn('uppercase', levelClass(l.level))">{{ l.level || 'info' }}</span>
                <span class="flex min-w-0 flex-wrap items-baseline gap-x-2">
                    <span class="rounded bg-secondary px-1 text-[10px] text-muted-foreground">{{ l.trigger }}</span>
                    <span v-if="l.status" :class="statusClass(l.status)">{{ l.status }}</span>
                    <span v-if="l.duration_ms" class="text-subtle-foreground">{{ formatDuration(l.duration_ms) }}</span>
                    <span class="basis-full break-words whitespace-pre-wrap text-foreground/90">{{ l.message }}</span>
                </span>
            </div>
        </div>
    </div>
</template>
