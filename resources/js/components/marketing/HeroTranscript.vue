<script setup lang="ts">
import { RotateCcw } from '@lucide/vue';
import { computed, onBeforeUnmount, onMounted, ref } from 'vue';
import { highlight } from '@/lib/highlight';

/**
 * A terminal-style agent session that plays out line by line: an agent
 * creates a table with a vector column, adds a Go hook, proves it works and
 * hands back the REST endpoint. Tool names match mcp/*.go.
 */

type Step =
    | { kind: 'user'; text: string }
    | { kind: 'call'; tool: string; args: string[] }
    | { kind: 'code'; lang: string; code: string }
    | { kind: 'ok'; text: string }
    | { kind: 'fail'; text: string }
    | { kind: 'agent'; text: string }
    | { kind: 'shell'; text: string };

const steps: Step[] = [
    { kind: 'user', text: 'Store help articles with embeddings. Every article needs a title. Give me an API.' },
    {
        kind: 'call',
        tool: 'create_table',
        args: ['name: "articles", timestamps: true,', 'columns: title text, body text, embedding vector(768)'],
    },
    { kind: 'ok', text: 'articles · id, title, body, embedding F32_BLOB(768), created_at' },
    { kind: 'call', tool: 'create_function', args: ['slug: "require-title",', 'hooks: [{ table: "articles", event: "before_insert" }]'] },
    {
        kind: 'code',
        lang: 'go',
        code: `func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	if s, _ := w.New["title"].(string); s == "" {
		return tidepool.Reject(422, "articles need a title")
	}
	return nil
}`,
    },
    { kind: 'ok', text: 'require-title · version 1 · build ok' },
    { kind: 'call', tool: 'insert_rows', args: ['table: "articles", rows: [{ body: "Resetting your password" }]'] },
    { kind: 'fail', text: '422 articles need a title' },
    { kind: 'agent', text: 'Done. The hook rejects untitled articles. Your endpoint:' },
    {
        kind: 'shell',
        text: `curl "$TIDEPOOL_URL/rest/v1/$REF/articles?select=id,title" \\
  -H "Authorization: Bearer $ANON_KEY"`,
    },
];

const shown = ref(0);
const typed = ref(0);
let timer: ReturnType<typeof setTimeout> | undefined;
const reduced = ref(false);

const done = computed(() => shown.value >= steps.length);

function delayFor(step: Step): number {
    switch (step.kind) {
        case 'call':
            return 650;
        case 'code':
            return 900;
        case 'ok':
        case 'fail':
            return 700;
        default:
            return 800;
    }
}

function tick() {
    const current = steps[shown.value];
    if (!current) return;
    // The user's prompt is typed character by character; everything else appears whole.
    if (current.kind === 'user' && typed.value < current.text.length) {
        typed.value = Math.min(current.text.length, typed.value + 2);
        timer = setTimeout(tick, 22);
        return;
    }
    shown.value++;
    const next = steps[shown.value];
    if (next) timer = setTimeout(tick, delayFor(next));
}

function play() {
    clearTimeout(timer);
    if (reduced.value) {
        shown.value = steps.length;
        return;
    }
    shown.value = 0;
    typed.value = 0;
    timer = setTimeout(tick, 500);
}

onMounted(() => {
    reduced.value = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ?? false;
    play();
});
onBeforeUnmount(() => clearTimeout(timer));

const goHtml = (code: string) => highlight(code, 'go');
const shHtml = (code: string) => highlight(code, 'bash');
</script>

<template>
    <figure
        class="relative overflow-hidden rounded-2xl border border-border-strong bg-surface/90 shadow-[0_30px_80px_-30px_rgba(0,0,0,0.55)] backdrop-blur"
        aria-label="An AI agent building a backend through Tidepool's MCP server"
    >
        <div class="flex h-10 items-center gap-3 border-b px-4">
            <span class="flex gap-1.5" aria-hidden="true">
                <span class="size-2.5 rounded-full bg-border-strong" />
                <span class="size-2.5 rounded-full bg-border-strong" />
                <span class="size-2.5 rounded-full bg-border-strong" />
            </span>
            <span class="truncate font-mono text-[11px] text-subtle-foreground">agent · mcp → tidepool/mcp/&lt;ref&gt;</span>
            <button
                type="button"
                class="ml-auto flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] text-subtle-foreground transition-colors hover:text-foreground"
                :class="!done && 'invisible'"
                aria-label="Replay the session"
                @click="play"
            >
                <RotateCcw class="size-3" /> Replay
            </button>
        </div>

        <figcaption class="sr-only">
            An agent asks for a table of help articles with embeddings. It calls create_table for an articles table
            with a 768-dimension vector column, then create_function for a before_insert Go hook that rejects articles
            without a title. A test insert_rows call fails with 422 as intended, and the agent returns a curl command
            for the REST endpoint.
        </figcaption>
        <div aria-hidden="true" class="flex min-h-[30rem] flex-col lg:min-h-[37rem] gap-2.5 p-4 font-mono text-[12px] leading-[1.65] sm:p-5 sm:text-[12.5px]">
            <template v-for="(step, i) in steps" :key="i">
                <div v-if="i <= shown" :class="i === shown && step.kind !== 'user' && 'hidden'">
                    <p v-if="step.kind === 'user'" class="flex gap-2 text-foreground">
                        <span class="shrink-0 text-destructive" aria-hidden="true">›</span>
                        <span>
                            {{ i === shown ? step.text.slice(0, typed) : step.text
                            }}<span
                                v-if="i === shown"
                                class="ml-px inline-block h-[1.1em] w-[0.5em] translate-y-[0.2em] animate-pulse bg-brand"
                                aria-hidden="true"
                            />
                        </span>
                    </p>

                    <div v-else-if="step.kind === 'call'" class="flex gap-2">
                        <span class="mt-[0.45em] size-1.5 shrink-0 rounded-full bg-brand" aria-hidden="true" />
                        <div class="min-w-0">
                            <span class="rounded bg-brand/10 px-1.5 py-px text-brand-text">{{ step.tool }}</span>
                            <span v-for="(a, j) in step.args" :key="j" class="block pl-0.5 text-muted-foreground">{{ a }}</span>
                        </div>
                    </div>

                    <pre
                        v-else-if="step.kind === 'code'"
                        class="ml-3.5 overflow-x-auto rounded-lg border bg-code px-3 py-2 text-[11.5px] leading-[1.6]"
                    ><code class="hljs" v-html="goHtml(step.code)" /></pre>

                    <p v-else-if="step.kind === 'ok'" class="ml-3.5 text-muted-foreground">
                        <span class="text-brand-text">✓</span> {{ step.text }}
                    </p>

                    <p v-else-if="step.kind === 'fail'" class="ml-3.5 text-muted-foreground">
                        <span class="text-destructive">✕</span> {{ step.text }}
                        <span class="text-subtle-foreground">(as intended)</span>
                    </p>

                    <p v-else-if="step.kind === 'agent'" class="mt-1 flex gap-2 text-foreground">
                        <span class="shrink-0 text-brand-text" aria-hidden="true">◎</span>{{ step.text }}
                    </p>

                    <pre
                        v-else
                        class="ml-3.5 overflow-x-auto rounded-lg border border-brand/25 bg-brand/5 px-3 py-2 text-[11.5px] leading-[1.6]"
                    ><code class="hljs" v-html="shHtml(step.text)" /></pre>
                </div>
            </template>
        </div>
    </figure>
</template>
