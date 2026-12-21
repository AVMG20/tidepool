<script setup lang="ts">
import { computed } from 'vue';
import CodeBlock from '@/components/CodeBlock.vue';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { agentPrompt, agentsMd, skillInstall } from '@/lib/snippets';
import type { Project } from '@/types';

const props = defineProps<{ project: Project }>();

const info = computed(() => ({
    url: props.project.api_url,
    ref: props.project.ref,
    name: props.project.name,
    anonKey: props.project.anon_key,
}));
</script>

<template>
    <Tabs default-value="prompt" class="min-w-0">
        <TabsList class="flex-wrap">
            <TabsTrigger value="prompt">Prompt</TabsTrigger>
            <TabsTrigger value="agents-md">AGENTS.md</TabsTrigger>
            <TabsTrigger value="skill">Skill (optional)</TabsTrigger>
        </TabsList>
        <TabsContent value="prompt" class="mt-3 flex min-w-0 flex-col gap-2">
            <p class="text-xs text-muted-foreground">Paste this into any agent. The linked guide points it to everything else.</p>
            <CodeBlock :code="agentPrompt(info)" language="plaintext" title="Prompt" />
        </TabsContent>
        <TabsContent value="agents-md" class="mt-3 flex min-w-0 flex-col gap-2">
            <p class="text-xs text-muted-foreground">
                Add this to your app's <code class="font-mono">AGENTS.md</code> or <code class="font-mono">CLAUDE.md</code> so every session
                knows where the backend and its docs are.
            </p>
            <CodeBlock :code="agentsMd(info)" language="plaintext" title="AGENTS.md" />
        </TabsContent>
        <TabsContent value="skill" class="mt-3 flex min-w-0 flex-col gap-2">
            <p class="text-xs text-muted-foreground">
                Installs the Tidepool guide as a Claude Code skill, so it loads by itself whenever you work on a Tidepool app. Other
                agents can read <a :href="`${project.api_url}/llms.txt`" target="_blank" class="text-brand-text hover:underline">/llms.txt</a>.
            </p>
            <CodeBlock :code="skillInstall(project.api_url)" language="bash" title="Terminal" />
        </TabsContent>
    </Tabs>
</template>
