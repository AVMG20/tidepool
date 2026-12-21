<script setup lang="ts">
import { usePage } from '@inertiajs/vue3';
import { Plug } from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import CodeBlock from '@/components/CodeBlock.vue';
import CopyField from '@/components/CopyField.vue';
import AgentSetup from '@/components/project/AgentSetup.vue';
import { Button } from '@/components/ui/button';
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogHeader,
    DialogTitle,
    DialogTrigger,
} from '@/components/ui/dialog';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useApi } from '@/composables/useApi';
import { claudeMcp, curlSelect, envFile, esmImport, jsClient, mcpUrl, sdkDownload } from '@/lib/snippets';
import type { Project, Table } from '@/types';

const props = defineProps<{ project: Project }>();
const open = ref(false);
const trigger = ref<InstanceType<typeof Button> | null>(null);
const page = usePage<{ tables?: (Table | string)[]; schema?: Table[]; table?: Table | null }>();
const api = useApi();
const fetched = ref<string | null>(null);

/** A real table for the examples: from this page's props, else fetched once. */
const fromProps = computed<string | null>(() => {
    const p = page.props;
    if (p.table && typeof p.table === 'object') return p.table.name;
    const list = (p.tables ?? p.schema ?? []) as (Table | string)[];
    for (const t of list) {
        if (typeof t === 'string') return t;
        if (t.type === 'table') return t.name;
    }
    return null;
});
const table = computed(() => fromProps.value ?? fetched.value);

watch(open, async (o) => {
    if (!o || fromProps.value || fetched.value) return;
    const res = await api.get<Table[]>('/tables');
    if (!res.error) fetched.value = res.data.find((t) => t.type === 'table')?.name ?? null;
});

const info = computed(() => ({
    url: props.project.api_url,
    ref: props.project.ref,
    anonKey: props.project.anon_key,
    table: table.value,
}));

/** Return focus without the keyboard focus ring, so the button doesn't stay highlighted. */
function restoreFocus(e: Event) {
    e.preventDefault();
    const el = trigger.value?.$el as HTMLElement | undefined;
    el?.focus({ preventScroll: true, focusVisible: false } as FocusOptions);
}
</script>

<template>
    <Dialog v-model:open="open">
        <DialogTrigger as-child>
            <Button ref="trigger" variant="outline" size="sm" aria-label="Connect" class="max-sm:size-7 max-sm:px-0"><Plug /> <span class="hidden sm:inline">Connect</span></Button>
        </DialogTrigger>
        <DialogContent class="sm:max-w-2xl" @close-auto-focus="restoreFocus">
            <DialogHeader>
                <DialogTitle>Connect to {{ project.name }}</DialogTitle>
                <DialogDescription>
                    Use the anon key in browsers and apps. It can read rows and listen to realtime; anything more
                    needs a signed-in user or a service key on your server.
                </DialogDescription>
            </DialogHeader>

            <div class="grid gap-3 sm:grid-cols-2">
                <CopyField label="API URL" :value="project.api_url" />
                <CopyField label="Project ref" :value="project.ref" />
                <CopyField class="sm:col-span-2" label="Anon key" :value="project.anon_key || 'No anon key yet'" />
            </div>

            <Tabs default-value="agent" class="mt-1 min-w-0">
                <TabsList>
                    <TabsTrigger value="agent">Agent</TabsTrigger>
                    <TabsTrigger value="js">JavaScript</TabsTrigger>
                    <TabsTrigger value="esm">Script tag</TabsTrigger>
                    <TabsTrigger value="curl">REST</TabsTrigger>
                    <TabsTrigger value="mcp">MCP</TabsTrigger>
                </TabsList>
                <TabsContent value="agent" class="mt-3 flex min-w-0 flex-col gap-3">
                    <AgentSetup :project="project" />
                </TabsContent>
                <TabsContent value="js" class="mt-3 flex min-w-0 flex-col gap-3">
                    <CodeBlock :code="sdkDownload(info.url)" language="bash" title="Download the client" />
                    <CodeBlock :code="envFile(info)" language="bash" title=".env" />
                    <CodeBlock :code="jsClient(info)" language="typescript" title="tidepool.ts" />
                    <p v-if="!table" class="text-xs text-muted-foreground">
                        This project has no tables yet. Create one in the
                        <Link :href="`/project/${project.ref}/editor`" class="text-brand-text hover:underline">table editor</Link>, then
                        use its name in <code class="font-mono">from()</code>.
                    </p>
                </TabsContent>
                <TabsContent value="esm" class="mt-3 flex min-w-0 flex-col gap-3">
                    <p class="text-xs text-muted-foreground">
                        Every Tidepool install serves the client at <code class="font-mono">/sdk/tidepool.js</code>, so
                        you can use it without a bundler.
                    </p>
                    <CodeBlock :code="esmImport(info)" language="html" title="index.html" />
                </TabsContent>
                <TabsContent value="curl" class="mt-3 flex min-w-0 flex-col gap-3">
                    <CodeBlock :code="curlSelect(info)" language="bash" title="Read rows" />
                </TabsContent>
                <TabsContent value="mcp" class="mt-3 flex min-w-0 flex-col gap-3">
                    <p class="text-xs text-muted-foreground">
                        Give an agent a project token (API keys page) and point it at this project's MCP server.
                    </p>
                    <CodeBlock :code="claudeMcp(mcpUrl(project.api_url, project.ref))" language="bash" title="Claude Code" />
                    <Button variant="link" size="sm" class="self-start px-0" as-child>
                        <Link :href="`/project/${project.ref}/mcp`">More agents and the tool list →</Link>
                    </Button>
                </TabsContent>
            </Tabs>
        </DialogContent>
    </Dialog>
</template>
