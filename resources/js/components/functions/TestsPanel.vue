<script setup lang="ts">
import { AlertCircle, CheckCircle2, FlaskConical, Loader2, Play, Rocket, XCircle } from '@lucide/vue';
import { ref } from 'vue';
import CodeEditor from '@/components/CodeEditor.vue';
import EmptyState from '@/components/EmptyState.vue';
import { errorPosition } from '@/components/functions/templates';
import { Button } from '@/components/ui/button';
import { useApi } from '@/composables/useApi';
import { formatDuration } from '@/lib/format';
import type { TestReport } from '@/types';

/** `draft` is what runs: the function as edited, saved or not. */
const props = defineProps<{ slug: string; draft: object; starter: string; saving: boolean }>();
const emit = defineEmits<{ save: []; deployAnyway: [] }>();
const source = defineModel<string>({ required: true });
/** The last report; `blocked` when it kept a save from deploying. */
const report = defineModel<TestReport | null>('report', { required: true });
const blocked = defineModel<boolean>('blocked', { required: true });

const api = useApi();
const editor = ref<InstanceType<typeof CodeEditor>>();
const running = ref(false);
/** Keeps the editor when its text is cleared. */
const writing = ref(source.value !== '');
const requestError = ref<string | null>(null);

async function run() {
    if (running.value) return;
    running.value = true;
    requestError.value = null;
    blocked.value = false;
    const res = await api.post<TestReport>(`/functions/${encodeURIComponent(props.slug)}/tests`, props.draft);
    running.value = false;
    report.value = res.data;
    requestError.value = res.error?.message ?? null;
}

/** Only the tests are in this editor, not the function. */
function goToBuildError() {
    const pos = report.value?.error?.startsWith('the tests ') && errorPosition(report.value.error);
    if (pos) editor.value?.selectLine(pos.line);
}
</script>

<template>
    <EmptyState
        v-if="!source && !writing"
        :icon="FlaskConical"
        title="No tests yet"
        description="Tests are Go funcs that call this function on an empty copy of the project's database. Once there are any, a save only deploys when they pass."
        class="m-4"
    >
        <Button variant="outline" size="sm" @click="
                writing = true;
                source = starter;
            ">Write a test</Button>
    </EmptyState>

    <div v-else class="flex h-full flex-col">
        <div class="min-h-0 flex-1">
            <CodeEditor ref="editor" v-model="source" language="go" label="Tests source" @run="run" @save="emit('save')" />
        </div>
        <div class="flex shrink-0 items-center gap-3 border-t px-3 py-2">
            <Button size="sm" variant="outline" :disabled="running || saving" @click="run">
                <Loader2 v-if="running" class="animate-spin" /><Play v-else /> Run tests
            </Button>
            <span v-if="report && !report.error" class="text-xs text-muted-foreground">
                {{ report.passed }} passed<template v-if="report.failed">, {{ report.failed }} failed</template>
                <span class="font-mono"> · {{ formatDuration(report.duration_ms) }}</span>
            </span>
        </div>

        <div v-if="requestError || report" class="max-h-[45%] shrink-0 overflow-y-auto border-t" aria-live="polite">
            <div v-if="blocked" class="flex items-center gap-3 border-b bg-destructive/5 px-3 py-2 text-xs">
                <span class="flex-1">Not deployed: the version that was live stays live.</span>
                <Button size="xs" variant="outline" :disabled="saving" @click="emit('deployAnyway')"><Rocket /> Deploy anyway</Button>
            </div>
            <p v-if="requestError && !report" class="px-3 py-2 text-xs text-destructive" role="alert">{{ requestError }}</p>
            <button
                v-if="report?.error"
                type="button"
                class="flex w-full items-start gap-2 px-3 py-2 text-left font-mono text-xs text-destructive"
                @click="goToBuildError"
            >
                <AlertCircle class="mt-0.5 size-3.5 shrink-0" />
                <span class="min-w-0 wrap-anywhere whitespace-pre-wrap">{{ report.error }}</span>
            </button>
            <ul v-if="report?.tests.length" class="divide-y">
                <li v-for="test in report.tests" :key="test.name" class="flex flex-col gap-1 px-3 py-2 text-xs">
                    <div class="flex items-center gap-2">
                        <CheckCircle2 v-if="test.ok" class="size-3.5 shrink-0 text-brand-text" aria-label="Passed" />
                        <XCircle v-else class="size-3.5 shrink-0 text-destructive" aria-label="Failed" />
                        <span class="min-w-0 flex-1 truncate font-mono" :title="test.name">{{ test.name }}</span>
                        <span class="font-mono text-[11px] text-subtle-foreground">{{ formatDuration(test.duration_ms) }}</span>
                    </div>
                    <component
                        :is="failure.line ? 'button' : 'p'"
                        v-for="(failure, i) in test.failures"
                        :key="i"
                        class="pl-5.5 text-left font-mono wrap-anywhere whitespace-pre-wrap text-destructive"
                        @click="failure.line && editor?.selectLine(failure.line)"
                    >
                        <span v-if="failure.line" class="underline underline-offset-2">line {{ failure.line }}</span>
                        {{ failure.message }}
                    </component>
                    <details v-if="test.logs.length" :open="!test.ok" class="pl-5.5">
                        <summary class="cursor-pointer text-muted-foreground hover:text-foreground">Logs</summary>
                        <pre class="mt-1 font-mono text-[11.5px] leading-5 wrap-anywhere whitespace-pre-wrap text-muted-foreground">{{ test.logs.join('\n') }}</pre>
                    </details>
                </li>
            </ul>
        </div>
    </div>
</template>
