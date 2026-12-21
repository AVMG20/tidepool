<script setup lang="ts">
import { Plug } from '@lucide/vue';
import { computed } from 'vue';
import CodeBlock from '@/components/CodeBlock.vue';
import CopyField from '@/components/CopyField.vue';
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
import { claudeMcp, curlSelect, envFile, esmImport, jsClient, mcpUrl, npmInstall } from '@/lib/snippets';
import type { Project } from '@/types';

const props = defineProps<{ project: Project }>();
const info = computed(() => ({ url: props.project.api_url, ref: props.project.ref, anonKey: props.project.anon_key }));
</script>

<template>
    <Dialog>
        <DialogTrigger as-child>
            <Button variant="outline" size="sm"><Plug /> Connect</Button>
        </DialogTrigger>
        <DialogContent class="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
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

            <Tabs default-value="js" class="mt-1">
                <TabsList>
                    <TabsTrigger value="js">JavaScript</TabsTrigger>
                    <TabsTrigger value="esm">Script tag</TabsTrigger>
                    <TabsTrigger value="curl">REST</TabsTrigger>
                    <TabsTrigger value="mcp">MCP</TabsTrigger>
                </TabsList>
                <TabsContent value="js" class="mt-3 flex flex-col gap-3">
                    <CodeBlock :code="npmInstall" language="bash" title="Install" />
                    <CodeBlock :code="envFile(info)" language="bash" title=".env" />
                    <CodeBlock :code="jsClient(info)" language="typescript" title="tidepool.ts" />
                </TabsContent>
                <TabsContent value="esm" class="mt-3 flex flex-col gap-3">
                    <p class="text-xs text-muted-foreground">
                        Every Tidepool install serves the client at <code class="font-mono">/sdk/tidepool.js</code>, so
                        you can use it without a bundler.
                    </p>
                    <CodeBlock :code="esmImport(info)" language="html" title="index.html" />
                </TabsContent>
                <TabsContent value="curl" class="mt-3 flex flex-col gap-3">
                    <CodeBlock :code="curlSelect(info)" language="bash" title="Read rows" />
                </TabsContent>
                <TabsContent value="mcp" class="mt-3 flex flex-col gap-3">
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
