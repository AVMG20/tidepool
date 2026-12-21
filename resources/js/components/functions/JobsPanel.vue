<script setup lang="ts">
import { AlertTriangle, ListPlus, Loader2, Play } from '@lucide/vue';
import { computed, ref } from 'vue';
import { toast } from 'vue-sonner';
import CodeEditor from '@/components/CodeEditor.vue';
import Field from '@/components/Field.vue';
import JobsList from '@/components/functions/JobsList.vue';
import SchedulesEditor from '@/components/functions/SchedulesEditor.vue';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { useApi } from '@/composables/useApi';
import { formatDuration } from '@/lib/format';
import type { FunctionJob } from '@/types';

const props = defineProps<{
    slug: string;
    jobs: FunctionJob[];
    hasJobFunc: boolean;
    enabled: boolean;
    dirty: boolean;
    active: boolean;
}>();
const schedules = defineModel<string[]>('schedules', { required: true });
const emit = defineEmits<{ invoked: [] }>();

const api = useApi();
const payload = ref('{\n  "id": 1\n}');
const running = ref<'test' | 'queue' | null>(null);
const list = ref<InstanceType<typeof JobsList>>();

interface JobTest {
    ok: boolean;
    error?: string;
    logs?: string[];
    duration_ms?: number;
}
const result = ref<JobTest | null>(null);

const payloadError = computed(() => {
    if (!payload.value.trim()) return null;
    try {
        JSON.parse(payload.value);
        return null;
    } catch (e) {
        return e instanceof Error ? e.message : 'Invalid JSON';
    }
});
const parsed = () => (payload.value.trim() ? JSON.parse(payload.value) : null);

async function runNow() {
    if (payloadError.value) return;
    running.value = 'test';
    const res = await api.post<JobTest>(`/functions/${encodeURIComponent(props.slug)}/invoke`, { job: parsed() });
    running.value = null;
    emit('invoked');
    if (res.error) {
        result.value = { ok: false, error: res.error.message };
        return;
    }
    result.value = res.data;
}

async function queue() {
    if (payloadError.value) return;
    running.value = 'queue';
    const res = await api.post<FunctionJob>(`/functions/${encodeURIComponent(props.slug)}/jobs`, { payload: parsed() });
    running.value = null;
    if (res.error) return toast.error('Could not queue the job', { description: res.error.message });
    toast.success(`Queued job #${res.data.id}`, { description: 'It runs in the background within a second.' });
    void list.value?.refresh();
}
</script>

<template>
    <div class="flex flex-col gap-6 p-4">
        <SchedulesEditor v-model="schedules" :has-job-func="hasJobFunc" :enabled="enabled" />

        <section class="flex flex-col gap-3 border-t pt-5" aria-labelledby="run-job-heading">
            <div class="flex flex-col gap-1">
                <h3 id="run-job-heading" class="text-sm font-medium">Run a job</h3>
                <p class="text-xs text-muted-foreground">
                    <strong class="font-medium text-foreground">Run now</strong> calls
                    <code class="font-mono text-foreground">Job</code> once and shows the result.
                    <strong class="font-medium text-foreground">Queue</strong> adds it to the queue, like
                    <code class="font-mono text-foreground">ctx.Queue("{{ slug }}", payload)</code>, with retries.
                </p>
            </div>
            <div
                v-if="!hasJobFunc"
                class="flex items-start gap-2 rounded-md border border-warning/30 bg-warning/5 px-3 py-2 text-xs text-warning"
            >
                <AlertTriangle class="mt-0.5 size-3.5 shrink-0" />
                Add a <code class="font-mono">func Job</code> to the source to run jobs.
            </div>
            <p v-else-if="dirty" class="text-xs text-info">
                You have unsaved changes. Jobs run the last saved version.
            </p>
            <Field label="Payload" :error="payloadError" hint="Any JSON value, read with job.JSON(&v).">
                <div class="h-28 overflow-hidden rounded-md border">
                    <CodeEditor
                        v-model="payload"
                        language="json"
                        :line-numbers="false"
                        label="Job payload"
                        @run="runNow"
                    />
                </div>
            </Field>
            <div class="flex gap-2">
                <Button size="sm" :disabled="!!running || !!payloadError || !hasJobFunc" @click="runNow">
                    <Loader2 v-if="running === 'test'" class="animate-spin" /><Play v-else /> Run now
                </Button>
                <Button
                    size="sm"
                    variant="outline"
                    :disabled="!!running || !!payloadError || !hasJobFunc"
                    @click="queue"
                >
                    <Loader2 v-if="running === 'queue'" class="animate-spin" /><ListPlus v-else /> Queue
                </Button>
            </div>

            <div v-if="result" class="flex flex-col gap-2" aria-label="Result">
                <div class="flex items-center gap-2">
                    <span class="label-xs">Result</span>
                    <Badge :variant="result.ok ? 'default' : 'destructive'">{{ result.ok ? 'ok' : 'error' }}</Badge>
                    <span v-if="result.duration_ms !== undefined" class="font-mono text-[11px] text-muted-foreground">
                        {{ formatDuration(result.duration_ms) }}
                    </span>
                </div>
                <p
                    v-if="result.error"
                    class="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 font-mono text-xs break-words text-destructive"
                >
                    {{ result.error }}
                </p>
                <pre
                    v-if="result.logs?.length"
                    class="max-h-48 overflow-auto rounded-md border bg-code p-3 font-mono text-[11.5px] leading-5"
                    >{{ result.logs.join('\n') }}</pre>
            </div>
        </section>

        <div class="border-t pt-5">
            <JobsList ref="list" :initial="jobs" :slug="slug" :active="active" />
        </div>
    </div>
</template>
