<script setup lang="ts">
import { Bot, Building2, FolderKanban, KeyRound, ShieldCheck } from '@lucide/vue';
import { computed, ref } from 'vue';
import CodeBlock from '@/components/CodeBlock.vue';
import CopyField from '@/components/CopyField.vue';
import PageHeader from '@/components/PageHeader.vue';
import AgentSetup from '@/components/project/AgentSetup.vue';
import { mcpToolGroups } from '@/components/project/mcpTools';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import ProjectLayout from '@/layouts/ProjectLayout.vue';
import { claudeMcp, cursorMcp, genericMcp, vscodeMcp } from '@/lib/snippets';
import { cn } from '@/lib/utils';
import type { Project } from '@/types';

const props = defineProps<{ project: Project; mcp_url: string; account_mcp_url: string }>();

const target = ref<'project' | 'account'>('project');
const url = computed(() => (target.value === 'project' ? props.mcp_url : props.account_mcp_url));
const tokenHint = computed(() => (target.value === 'project' ? 'tp_sk_...' : 'tp_pat_...'));

const curl = computed(
    () => `# 1. Initialize a session
curl -s ${url.value} \\
  -H "Authorization: Bearer ${tokenHint.value}" \\
  -H "Content-Type: application/json" \\
  -H "Accept: application/json, text/event-stream" \\
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"curl","version":"1"}}}'

# 2. List the tools
curl -s ${url.value} \\
  -H "Authorization: Bearer ${tokenHint.value}" \\
  -H "Content-Type: application/json" \\
  -H "Accept: application/json, text/event-stream" \\
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'`,
);

const prompt = computed(
    () =>
        `Using the tidepool MCP server, create a "posts" table (title text not null, body text, public boolean default false, embedding vector(1536)), add a "comments" table that references posts, and write a before_insert Go hook on comments that rejects comments on posts that are not public.`,
);
const toolCount = mcpToolGroups.reduce((n, g) => n + g.tools.length, 0);
</script>

<template>
    <ProjectLayout title="MCP & agents">
        <PageHeader
            title="MCP & agents"
            description="Tidepool speaks the Model Context Protocol. Connect Claude Code, Cursor or any MCP client and your agent can design the schema, query data, write Go functions and wire up webhooks."
        />

        <section aria-label="Server" class="grid gap-3 md:grid-cols-2">
            <button
                v-for="opt in [
                    {
                        key: 'project',
                        icon: FolderKanban,
                        title: 'This project',
                        body: 'Scoped to one project. Use a project service key; its scopes limit which tools work.',
                        url: mcp_url,
                    },
                    {
                        key: 'account',
                        icon: Building2,
                        title: 'Your whole account',
                        body: 'Every project you own, plus creating projects. Use an account token; tools take a project argument.',
                        url: account_mcp_url,
                    },
                ] as const"
                :key="opt.key"
                type="button"
                :aria-pressed="target === opt.key"
                :class="
                    cn(
                        'flex flex-col gap-2 rounded-lg border bg-card p-4 text-left transition-colors hover:border-border-strong',
                        target === opt.key && 'border-brand/50 bg-brand/5 ring-1 ring-brand/30',
                    )
                "
                @click="target = opt.key"
            >
                <div class="flex items-center gap-2">
                    <component :is="opt.icon" class="size-4 text-brand-text" />
                    <span class="text-sm font-medium">{{ opt.title }}</span>
                </div>
                <p class="text-xs text-muted-foreground">{{ opt.body }}</p>
                <span class="truncate font-mono text-xs text-foreground">{{ opt.url }}</span>
            </button>
        </section>

        <section aria-labelledby="guide-heading" class="flex flex-col gap-3 rounded-lg border bg-card p-4">
            <div>
                <h2 id="guide-heading" class="text-sm font-medium">Teach your agent Tidepool</h2>
                <p class="text-xs text-muted-foreground">
                    Point it at <a :href="`${project.api_url}/skill.md`" target="_blank" class="font-mono text-brand-text hover:underline">/skill.md</a>:
                    a short guide that links to every doc it may need.
                </p>
            </div>
            <AgentSetup :project="project" />
        </section>

        <section aria-labelledby="setup-heading" class="flex flex-col gap-4 rounded-lg border bg-card p-4">
            <div class="flex flex-wrap items-start justify-between gap-3">
                <div>
                    <h2 id="setup-heading" class="text-sm font-medium">Add the server to your agent</h2>
                    <p class="text-xs text-muted-foreground">
                        Replace <code class="font-mono text-foreground">{{ tokenHint }}</code> with a
                        {{ target === 'project' ? 'project service key' : 'personal account token' }}.
                    </p>
                </div>
                <Button variant="outline" size="sm" as-child>
                    <Link :href="target === 'project' ? `/project/${project.ref}/api-keys` : '/account/tokens'">
                        <KeyRound /> Create a {{ target === 'project' ? 'service key' : 'account token' }}
                    </Link>
                </Button>
            </div>
            <CopyField label="Server URL" :value="url" />
            <Tabs default-value="claude">
                <TabsList class="flex-wrap">
                    <TabsTrigger value="claude">Claude Code</TabsTrigger>
                    <TabsTrigger value="cursor">Cursor</TabsTrigger>
                    <TabsTrigger value="vscode">VS Code</TabsTrigger>
                    <TabsTrigger value="other">Claude Desktop & others</TabsTrigger>
                    <TabsTrigger value="curl">curl</TabsTrigger>
                </TabsList>
                <TabsContent value="claude" class="mt-3 flex flex-col gap-2">
                    <CodeBlock :code="claudeMcp(url, tokenHint)" language="bash" title="Terminal" />
                    <p class="text-xs text-muted-foreground">
                        Add <code class="font-mono">--scope project</code> to share it through
                        <code class="font-mono">.mcp.json</code> (keep the token in an env var then). Run
                        <code class="font-mono">/mcp</code> inside Claude Code to check the connection.
                    </p>
                </TabsContent>
                <TabsContent value="cursor" class="mt-3">
                    <CodeBlock :code="cursorMcp(url, tokenHint)" language="json" title=".cursor/mcp.json" />
                </TabsContent>
                <TabsContent value="vscode" class="mt-3">
                    <CodeBlock :code="vscodeMcp(url, tokenHint)" language="json" title=".vscode/mcp.json" />
                </TabsContent>
                <TabsContent value="other" class="mt-3 flex flex-col gap-2">
                    <p class="text-xs text-muted-foreground">
                        Clients that only speak stdio can reach the HTTP server through
                        <code class="font-mono">mcp-remote</code>.
                    </p>
                    <CodeBlock :code="genericMcp(url, tokenHint)" language="json" title="claude_desktop_config.json" />
                </TabsContent>
                <TabsContent value="curl" class="mt-3">
                    <CodeBlock :code="curl" language="bash" title="Streamable HTTP, JSON-RPC 2.0" />
                </TabsContent>
            </Tabs>
        </section>

        <div class="grid gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]">
            <section aria-labelledby="tools-heading" class="flex min-w-0 flex-col gap-3">
                <div class="flex items-center justify-between">
                    <h2 id="tools-heading" class="text-sm font-medium">Tools</h2>
                    <span class="text-xs text-muted-foreground">{{ toolCount }} tools</span>
                </div>
                <div class="divide-y overflow-hidden rounded-lg border bg-card">
                    <div v-for="group in mcpToolGroups" :key="group.title" class="flex flex-col">
                        <div class="bg-surface px-4 py-2 label-xs">{{ group.title }}</div>
                        <ul class="divide-y">
                            <li
                                v-for="tool in group.tools"
                                :key="tool.name"
                                :class="cn('flex flex-wrap items-center gap-x-3 gap-y-1 px-4 py-2', tool.accountOnly && target === 'project' && 'opacity-50')"
                            >
                                <code class="w-40 shrink-0 font-mono text-xs text-foreground">{{ tool.name }}</code>
                                <span class="min-w-0 flex-1 text-xs text-muted-foreground">{{ tool.description }}</span>
                                <Badge v-if="tool.accountOnly" variant="outline">account</Badge>
                                <Badge v-if="tool.scope" variant="secondary" class="font-mono">{{ tool.scope }}</Badge>
                            </li>
                        </ul>
                    </div>
                </div>
            </section>

            <aside class="flex flex-col gap-4 self-start">
                <div class="flex flex-col gap-3 rounded-lg border bg-card p-4">
                    <div class="flex items-center gap-2">
                        <Bot class="size-4 text-brand-text" />
                        <h2 class="text-sm font-medium">Try a prompt</h2>
                    </div>
                    <CodeBlock :code="prompt" language="text" bare wrap />
                </div>
                <div class="flex flex-col gap-2 rounded-lg border bg-card p-4">
                    <div class="flex items-center gap-2">
                        <ShieldCheck class="size-4 text-brand-text" />
                        <h2 class="text-sm font-medium">Keep agents in bounds</h2>
                    </div>
                    <p class="text-xs leading-5 text-muted-foreground">
                        A token's scopes decide which tools succeed. Give a read-only agent a key with just
                        <code class="font-mono">data:read</code>; give a builder <code class="font-mono">schema:write</code>
                        and <code class="font-mono">functions:write</code>. Everything an agent does shows up in the
                        dashboard, so you can review it.
                    </p>
                    <Link href="/docs/mcp" class="text-xs text-brand-text hover:underline">MCP & agents guide →</Link>
                </div>
            </aside>
        </div>
    </ProjectLayout>
</template>
