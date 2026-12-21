<script setup lang="ts">
import { AlertTriangle, Loader2, Play } from '@lucide/vue';
import { computed, ref } from 'vue';
import CodeBlock from '@/components/CodeBlock.vue';
import CodeEditor from '@/components/CodeEditor.vue';
import CopyField from '@/components/CopyField.vue';
import Field from '@/components/Field.vue';
import JsonView from '@/components/JsonView.vue';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Textarea } from '@/components/ui/textarea';
import { useApi } from '@/composables/useApi';
import { formatDuration } from '@/lib/format';
import { cn } from '@/lib/utils';
import type { Project } from '@/types';

const props = defineProps<{ slug: string; project: Project; http: boolean; isPublic: boolean; dirty: boolean }>();
const emit = defineEmits<{ invoked: [] }>();

const api = useApi();
const methods = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE'] as const;
const method = ref<string>('POST');
const path = ref('/');
const query = ref('');
const headers = ref('');
const body = ref('{\n  "name": "Tidepool"\n}');
const running = ref(false);

interface InvokeReply {
    status: number;
    headers?: Record<string, string>;
    logs?: string[];
    error?: string;
    duration_ms?: number;
    body?: unknown;
}
const reply = ref<InvokeReply | null>(null);
const requestError = ref<string | null>(null);

const url = computed(() => `${props.project.api_url}/functions/v1/${props.project.ref}/${props.slug}`);
const bodyError = computed(() => {
    if (!hasBody.value || !body.value.trim()) return null;
    try {
        JSON.parse(body.value);
        return null;
    } catch (e) {
        return e instanceof Error ? e.message : 'Invalid JSON';
    }
});
const hasBody = computed(() => method.value !== 'GET' && method.value !== 'DELETE');

function parseQuery(q: string): Record<string, string> {
    return Object.fromEntries(new URLSearchParams(q.replace(/^\?/, '')));
}
function parseHeaders(h: string): Record<string, string> {
    const out: Record<string, string> = {};
    for (const line of h.split('\n')) {
        const i = line.indexOf(':');
        if (i > 0) out[line.slice(0, i).trim()] = line.slice(i + 1).trim();
    }
    return out;
}

const curl = computed(() => {
    const q = query.value.trim() ? `?${query.value.trim().replace(/^\?/, '')}` : '';
    const p = path.value && path.value !== '/' ? path.value : '';
    const lines = [`curl -X ${method.value} '${url.value}${p}${q}'`];
    if (!props.isPublic) lines.push(`  -H "Authorization: Bearer $TIDEPOOL_KEY"`);
    for (const [k, v] of Object.entries(parseHeaders(headers.value))) lines.push(`  -H "${k}: ${v}"`);
    if (hasBody.value && body.value.trim()) {
        lines.push(`  -H "Content-Type: application/json"`);
        lines.push(`  -d '${body.value.replace(/\s*\n\s*/g, ' ').trim()}'`);
    }
    return lines.join(' \\\n');
});

async function invoke() {
    if (bodyError.value) return;
    running.value = true;
    requestError.value = null;
    let parsed: unknown = undefined;
    if (hasBody.value && body.value.trim()) parsed = JSON.parse(body.value);
    const res = await api.post<InvokeReply>(`/functions/${encodeURIComponent(props.slug)}/invoke`, {
        method: method.value,
        path: path.value || '/',
        query: parseQuery(query.value),
        headers: parseHeaders(headers.value),
        body: parsed,
    });
    running.value = false;
    emit('invoked');
    if (res.error) {
        reply.value = null;
        requestError.value = res.error.message;
        return;
    }
    reply.value = res.data;
}

function statusVariant(s: number) {
    if (s >= 500) return 'destructive' as const;
    if (s >= 400) return 'warning' as const;
    return 'default' as const;
}
</script>

<template>
    <div class="flex flex-col gap-4 p-4">
        <div
            v-if="!http"
            class="flex items-start gap-2 rounded-md border border-warning/30 bg-warning/5 px-3 py-2 text-xs text-warning"
        >
            <AlertTriangle class="mt-0.5 size-3.5 shrink-0" />
            HTTP is turned off for this function, so it only runs as a hook. Turn on HTTP in the header to call it.
        </div>
        <div
            v-else-if="dirty"
            class="flex items-start gap-2 rounded-md border border-info/30 bg-info/5 px-3 py-2 text-xs text-info"
        >
            <AlertTriangle class="mt-0.5 size-3.5 shrink-0" />
            You have unsaved changes. Test runs use the last saved version.
        </div>

        <form novalidate class="flex flex-col gap-3" @submit.prevent="invoke">
            <div class="flex gap-2">
                <Select v-model="method">
                    <SelectTrigger class="w-28 font-mono text-xs" aria-label="Method"><SelectValue /></SelectTrigger>
                    <SelectContent>
                        <SelectItem v-for="m in methods" :key="m" :value="m" class="font-mono text-xs">{{ m }}</SelectItem>
                    </SelectContent>
                </Select>
                <Input v-model="path" aria-label="Path after the slug" placeholder="/" class="flex-1 font-mono text-xs" />
            </div>
            <Field label="Query string" for="test-query" optional>
                <Input id="test-query" v-model="query" placeholder="name=world&limit=5" class="font-mono text-xs" />
            </Field>
            <Field label="Headers" for="test-headers" optional hint="One per line, as Name: value.">
                <Textarea id="test-headers" v-model="headers" rows="2" placeholder="X-Request-Id: test-1" class="min-h-0 font-mono text-xs" />
            </Field>
            <Field v-if="hasBody" label="JSON body" :error="bodyError">
                <div class="h-36 overflow-hidden rounded-md border">
                    <CodeEditor v-model="body" language="json" :line-numbers="false" label="Request body" @run="invoke" />
                </div>
            </Field>
            <Button type="submit" :disabled="running || !!bodyError || !http" class="self-start">
                <Loader2 v-if="running" class="animate-spin" /><Play v-else /> Invoke
            </Button>
        </form>

        <p v-if="requestError" class="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-destructive" role="alert">
            {{ requestError }}
        </p>

        <section v-if="reply" class="flex flex-col gap-3" aria-label="Response">
            <div class="flex items-center gap-2">
                <span class="label-xs">Response</span>
                <Badge :variant="statusVariant(reply.status)" class="font-mono">{{ reply.status }}</Badge>
                <span v-if="reply.duration_ms !== undefined" class="font-mono text-[11px] text-muted-foreground">{{
                    formatDuration(reply.duration_ms)
                }}</span>
            </div>
            <p v-if="reply.error" class="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 font-mono text-xs text-destructive">
                {{ reply.error }}
            </p>
            <JsonView v-if="reply.body !== undefined && reply.body !== null && reply.body !== ''" :value="reply.body" max-height="18rem" />
            <p v-else-if="!reply.error" class="text-xs text-muted-foreground">Empty body.</p>
            <details v-if="reply.headers && Object.keys(reply.headers).length" class="text-xs">
                <summary class="cursor-pointer text-muted-foreground hover:text-foreground">Headers</summary>
                <dl class="mt-2 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 font-mono text-[11px]">
                    <template v-for="(v, k) in reply.headers" :key="k">
                        <dt class="text-muted-foreground">{{ k }}</dt>
                        <dd class="break-all">{{ v }}</dd>
                    </template>
                </dl>
            </details>
            <div v-if="reply.logs?.length" class="flex flex-col gap-1">
                <span class="label-xs">Logs</span>
                <pre class="max-h-48 overflow-auto rounded-md border bg-code p-3 font-mono text-[11.5px] leading-5">{{ reply.logs.join('\n') }}</pre>
            </div>
        </section>

        <div v-if="http" :class="cn('flex flex-col gap-3 border-t pt-4')">
            <CopyField label="Endpoint" :value="url" />
            <CodeBlock :code="curl" language="bash" title="curl" />
            <p class="text-xs text-muted-foreground">
                {{ isPublic ? 'Public: anyone can call it without a key.' : 'Needs a key: an anon or service key, or a signed-in user’s JWT.' }}
                From the JS client: <code class="font-mono text-foreground">tp.functions.invoke('{{ slug }}', { body })</code>.
            </p>
        </div>
    </div>
</template>
