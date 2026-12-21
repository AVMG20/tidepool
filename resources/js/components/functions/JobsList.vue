<script setup lang="ts">
import { useDocumentVisibility, useIntervalFn } from '@vueuse/core';
import { Clock, RefreshCw, RotateCcw, Trash2 } from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import { toast } from 'vue-sonner';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { useApi } from '@/composables/useApi';
import { confirm } from '@/composables/useConfirm';
import { timeUntil } from '@/lib/cron';
import { timeAgo } from '@/lib/format';
import type { FunctionJob } from '@/types';

const props = defineProps<{
    initial: FunctionJob[];
    /** Only this function's jobs; otherwise every job with its function. */
    slug?: string;
    /** Links function names to their editor. */
    functionUrl?: (slug: string) => string;
    active: boolean;
}>();

const api = useApi();
const jobs = ref<FunctionJob[]>([...(props.initial ?? [])]);
const loading = ref(false);
const busy = ref<number | null>(null);
const visibility = useDocumentVisibility();

const counts = computed(() => ({
    pending: jobs.value.filter((j) => j.status !== 'failed').length,
    failed: jobs.value.filter((j) => j.status === 'failed').length,
}));

async function refresh() {
    loading.value = true;
    const res = await api.get<FunctionJob[]>('/jobs', { query: { function: props.slug, limit: 50 } });
    loading.value = false;
    if (!res.error) jobs.value = res.data ?? [];
}

const { pause, resume } = useIntervalFn(refresh, 5000, { immediate: false });
watch(
    () => props.active && visibility.value === 'visible',
    (on) => (on ? resume() : pause()),
    { immediate: true },
);

async function retry(job: FunctionJob) {
    busy.value = job.id;
    const res = await api.post<FunctionJob>(`/jobs/${job.id}/retry`);
    busy.value = null;
    if (res.error) return toast.error('Could not retry the job', { description: res.error.message });
    jobs.value = jobs.value.map((j) => (j.id === job.id ? { ...j, ...res.data, function: j.function } : j));
    toast.success(`Job #${job.id} queued again`);
}

async function remove(job: FunctionJob) {
    if (job.status !== 'failed') {
        const ok = await confirm({
            title: `Delete job #${job.id}?`,
            description: 'It has not run yet and will never run.',
            confirmText: 'Delete job',
            destructive: true,
        });
        if (!ok) return;
    }
    busy.value = job.id;
    const res = await api.del(`/jobs/${job.id}`);
    busy.value = null;
    if (res.error) return toast.error('Could not delete the job', { description: res.error.message });
    jobs.value = jobs.value.filter((j) => j.id !== job.id);
}

function payloadText(job: FunctionJob) {
    if (job.payload === null || job.payload === undefined) return '';
    const s = JSON.stringify(job.payload);
    return s.length > 120 ? `${s.slice(0, 117)}…` : s;
}

function when(job: FunctionJob) {
    if (job.status === 'failed') return `failed ${timeAgo(job.run_at)}`;
    if (job.status === 'running') return `started ${timeAgo(job.started_at)}`;
    const until = timeUntil(job.run_at);
    return until === 'now' ? 'due now' : `runs ${until}`;
}

defineExpose({ refresh });
</script>

<template>
    <section class="flex flex-col gap-2" aria-label="Jobs">
        <div class="flex items-center gap-2">
            <h3 class="text-sm font-medium">Queue</h3>
            <Badge v-if="counts.pending" variant="info">{{ counts.pending }} pending</Badge>
            <Badge v-if="counts.failed" variant="destructive">{{ counts.failed }} failed</Badge>
            <Button
                variant="ghost"
                size="icon-sm"
                class="ml-auto"
                aria-label="Refresh jobs"
                :disabled="loading"
                @click="refresh"
            >
                <RefreshCw :class="loading && 'animate-spin'" />
            </Button>
        </div>

        <ul v-if="jobs.length" class="divide-y rounded-md border bg-card">
            <li v-for="job in jobs" :key="job.id" class="flex flex-col gap-1 px-3 py-2">
                <div class="flex items-center gap-2">
                    <Badge
                        :variant="
                            job.status === 'failed' ? 'destructive' : job.status === 'running' ? 'default' : 'info'
                        "
                    >
                        {{ job.status }}
                    </Badge>
                    <template v-if="!slug">
                        <Link
                            v-if="functionUrl"
                            :href="functionUrl(job.function)"
                            class="truncate font-mono text-xs text-foreground hover:text-brand-text"
                            >{{ job.function }}</Link
                        >
                        <span v-else class="truncate font-mono text-xs">{{ job.function }}</span>
                    </template>
                    <span
                        v-if="job.schedule"
                        class="inline-flex items-center gap-1 font-mono text-[11px] text-muted-foreground"
                        title="Queued by a schedule"
                    >
                        <Clock class="size-3" />{{ job.schedule }}
                    </span>
                    <span v-else class="font-mono text-[11px] text-subtle-foreground">#{{ job.id }}</span>
                    <span class="ml-auto shrink-0 text-[11px] text-muted-foreground" :title="job.run_at">{{
                        when(job)
                    }}</span>
                    <div class="flex shrink-0 items-center">
                        <Button
                            v-if="job.status === 'failed'"
                            variant="ghost"
                            size="icon-xs"
                            :aria-label="`Retry job ${job.id}`"
                            title="Retry now"
                            :disabled="busy === job.id"
                            @click="retry(job)"
                        >
                            <RotateCcw />
                        </Button>
                        <Button
                            v-if="job.status !== 'running'"
                            variant="ghost"
                            size="icon-xs"
                            :aria-label="`Delete job ${job.id}`"
                            title="Delete"
                            class="hover:text-destructive"
                            :disabled="busy === job.id"
                            @click="remove(job)"
                        >
                            <Trash2 />
                        </Button>
                    </div>
                </div>
                <p
                    v-if="payloadText(job)"
                    class="truncate font-mono text-[11px] text-muted-foreground"
                    :title="JSON.stringify(job.payload)"
                >
                    {{ payloadText(job) }}
                </p>
                <p
                    v-if="job.last_error"
                    class="line-clamp-2 font-mono text-[11px] break-words text-destructive"
                    :title="job.last_error"
                >
                    <span class="text-muted-foreground">attempt {{ job.attempts }}/{{ job.max_attempts }}:</span>
                    {{ job.last_error }}
                </p>
            </li>
        </ul>
        <p v-else class="rounded-md border border-dashed px-3 py-4 text-center text-xs text-muted-foreground">
            No pending or failed jobs. Successful jobs are removed; their output is in the logs.
        </p>
    </section>
</template>
