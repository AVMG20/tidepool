<script setup lang="ts">
import { Head, usePage } from '@inertiajs/vue3';
import { ArrowRight, Check, KeyRound, Workflow } from '@lucide/vue';
import { computed } from 'vue';
import CodeBlock from '@/components/CodeBlock.vue';
import MarketingFooter from '@/components/MarketingFooter.vue';
import MarketingHeader from '@/components/MarketingHeader.vue';
import CodeSample from '@/components/marketing/CodeSample.vue';
import FeatureGrid from '@/components/marketing/FeatureGrid.vue';
import { Button } from '@/components/ui/button';
import { claudeMcp } from '@/lib/snippets';
import type { SharedProps } from '@/types';

const page = usePage<SharedProps>();
const signedIn = computed(() => !!page.props.auth?.user);
const startHref = computed(() => (signedIn.value ? '/projects' : '/register'));
const startLabel = computed(() => (signedIn.value ? 'Open dashboard' : 'Start your project'));
const origin = computed(() =>
    typeof window === 'undefined' ? 'https://your-tidepool.example.com' : window.location.origin,
);

type Line =
    | { kind: 'user'; text: string }
    | { kind: 'call'; tool: string; args: string; result: string; error?: boolean }
    | { kind: 'agent'; text: string };

const session: Line[] = [
    { kind: 'user', text: 'Add comments to posts, but only allow them on public posts.' },
    { kind: 'call', tool: 'describe_table', args: '"posts"', result: 'id, title, public boolean, created_at' },
    {
        kind: 'call',
        tool: 'create_table',
        args: '"comments", post_id → posts.id, body text',
        result: 'created comments (4 columns)',
    },
    {
        kind: 'call',
        tool: 'create_function',
        args: '"guard-comments", hook comments.before_insert',
        result: 'version 1, build ok',
    },
    {
        kind: 'call',
        tool: 'insert_rows',
        args: '"comments", { post_id: 7 }',
        result: '422 comments need a public post',
        error: true,
    },
    {
        kind: 'agent',
        text: 'Done. A Go hook rejects comments on private posts; I checked it with a test insert.',
    },
];

const abilities = [
    'Design tables, columns, indexes and vector columns',
    'Query, insert, update and delete rows, or run SQL',
    'Write Go functions and hooks, invoke them and read their logs',
    'Set secrets, manage webhooks, buckets, users and keys',
];
</script>

<template>
    <Head title="Tidepool: the backend your agents can build" />
    <div class="min-h-dvh bg-background">
        <MarketingHeader />

        <main>
            <!-- Hero -->
            <section class="relative overflow-hidden border-b">
                <div
                    class="pointer-events-none absolute inset-0 bg-grid [mask-image:radial-gradient(ellipse_60%_60%_at_25%_0%,black,transparent)]"
                    aria-hidden="true"
                />
                <div
                    class="relative mx-auto grid max-w-7xl gap-10 px-4 pt-16 pb-20 sm:px-6 sm:pt-24 lg:grid-cols-[1.15fr_1fr] lg:gap-16 lg:pt-28 lg:pb-24"
                >
                    <div class="flex flex-col gap-8">
                        <Link
                            href="/docs/mcp"
                            class="inline-flex w-fit items-center gap-2 rounded-full border bg-surface px-3 py-1 text-xs text-muted-foreground transition-colors hover:border-border-strong hover:text-foreground"
                        >
                            <span class="size-1.5 rounded-full bg-brand" />
                            Every feature is an API and an MCP tool
                            <ArrowRight class="size-3" />
                        </Link>
                        <h1
                            class="text-[2.75rem] leading-[1.04] font-medium tracking-tight text-foreground sm:text-6xl lg:text-7xl"
                        >
                            Build in a weekend
                            <span class="block text-brand-text">Ship with your agents</span>
                        </h1>
                        <div class="flex flex-wrap gap-3">
                            <Button size="lg" as-child>
                                <Link :href="startHref">{{ startLabel }}</Link>
                            </Button>
                            <Button size="lg" variant="outline" as-child>
                                <Link href="/docs">Read the docs</Link>
                            </Button>
                        </div>
                    </div>
                    <div class="flex flex-col justify-end gap-6 lg:pb-2">
                        <p class="text-lg leading-8 text-muted-foreground">
                            Start your project with a <span class="text-foreground">Turso database</span>. Add
                            Authentication, Data APIs, Go Functions, Realtime, Storage and Vector search.
                        </p>
                        <p class="text-lg leading-8 text-muted-foreground">
                            Then connect Claude Code or Cursor. The MCP server lets an agent design the schema, write the
                            business rules in Go and test them, while you review in the dashboard.
                        </p>
                        <p class="flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-xs text-subtle-foreground">
                            <span>Self-hosted</span><span aria-hidden="true">·</span><span>One binary</span
                            ><span aria-hidden="true">·</span><span>Built on Turso</span><span aria-hidden="true">·</span
                            ><span>MIT</span>
                        </p>
                    </div>
                </div>
            </section>

            <!-- Feature grid -->
            <section aria-labelledby="features-heading" class="mx-auto max-w-7xl px-4 pt-16 pb-6 sm:px-6 lg:pt-20">
                <h2 id="features-heading" class="sr-only">Features</h2>
                <FeatureGrid />
                <p class="mt-10 text-2xl leading-snug tracking-tight text-foreground sm:text-3xl">
                    Use one or all.
                    <span class="text-muted-foreground"
                        >One binary, one database file per project, every feature behind an API.</span
                    >
                </p>
            </section>

            <!-- Code sample -->
            <section aria-labelledby="code-heading" class="mx-auto max-w-7xl px-4 py-20 sm:px-6 lg:py-28">
                <div class="grid items-center gap-10 lg:grid-cols-[minmax(0,0.8fr)_minmax(0,1.2fr)] lg:gap-16">
                    <div class="flex flex-col gap-5">
                        <span class="label-xs">Developers</span>
                        <h2 id="code-heading" class="text-3xl font-medium tracking-tight text-foreground sm:text-4xl">
                            Use the tools you already know
                        </h2>
                        <p class="leading-7 text-muted-foreground">
                            <code class="font-mono text-[0.9em] text-foreground">@tidepool/js</code> works in React,
                            Next.js, Vue, Svelte, Node and plain HTML. Every install also serves it at
                            <code class="font-mono text-[0.9em] text-foreground">/sdk/tidepool.js</code>, so a script tag
                            is enough.
                        </p>
                        <ul class="flex flex-col gap-2.5 text-sm text-muted-foreground">
                            <li class="flex items-center gap-2">
                                <Check class="size-4 shrink-0 text-brand-text" /> Every call resolves to
                                <code class="font-mono text-foreground">{ data, error }</code>
                            </li>
                            <li class="flex items-center gap-2">
                                <Check class="size-4 shrink-0 text-brand-text" /> Typed, thenable queries with zero
                                dependencies
                            </li>
                            <li class="flex items-center gap-2">
                                <Check class="size-4 shrink-0 text-brand-text" /> Rules in Go hooks, not in policies
                            </li>
                        </ul>
                    </div>
                    <CodeSample />
                </div>
            </section>

            <!-- Agents -->
            <section aria-labelledby="agents-heading" class="border-y bg-surface">
                <div class="mx-auto grid max-w-7xl gap-12 px-4 py-20 sm:px-6 lg:grid-cols-2 lg:gap-16 lg:py-28">
                    <div class="flex min-w-0 flex-col gap-6">
                        <span class="label-xs">MCP & agents</span>
                        <h2 id="agents-heading" class="text-3xl font-medium tracking-tight text-foreground sm:text-4xl">
                            Agents manage everything over MCP
                        </h2>
                        <p class="leading-7 text-muted-foreground">
                            Each project has an MCP server at
                            <code class="font-mono text-foreground">/mcp/&lt;ref&gt;</code>, and your account has one at
                            <code class="font-mono text-foreground">/mcp</code> that covers all of your projects. Anything
                            you can do in the dashboard, an agent can do with a token.
                        </p>
                        <ul class="grid gap-2.5 text-sm text-muted-foreground sm:grid-cols-2">
                            <li v-for="a in abilities" :key="a" class="flex items-start gap-2">
                                <Check class="mt-0.5 size-4 shrink-0 text-brand-text" /> {{ a }}
                            </li>
                        </ul>
                        <CodeBlock
                            :code="claudeMcp(`${origin}/mcp/<ref>`, 'tp_sk_...')"
                            language="bash"
                            title="Connect Claude Code"
                        />
                        <div class="grid gap-5 sm:grid-cols-2">
                            <div class="flex flex-col gap-1.5">
                                <span class="flex items-center gap-2 text-sm font-medium text-foreground">
                                    <KeyRound class="size-4 text-brand-text" /> Scoped tokens
                                </span>
                                <p class="text-sm text-muted-foreground">
                                    Give each agent only the scopes it needs, from
                                    <code class="font-mono">data:read</code> to <code class="font-mono">schema:write</code>.
                                </p>
                            </div>
                            <div class="flex flex-col gap-1.5">
                                <span class="flex items-center gap-2 text-sm font-medium text-foreground">
                                    <Workflow class="size-4 text-brand-text" /> Rules in code
                                </span>
                                <p class="text-sm text-muted-foreground">
                                    There is no RLS. Hooks are Go that an agent can read, write and test like any other
                                    code.
                                </p>
                            </div>
                        </div>
                    </div>

                    <figure
                        class="flex min-w-0 flex-col self-center overflow-hidden rounded-xl border bg-background shadow-2xl shadow-black/20"
                    >
                        <figcaption class="flex h-10 items-center gap-2 border-b px-4">
                            <span class="size-2.5 rounded-full bg-border-strong" />
                            <span class="size-2.5 rounded-full bg-border-strong" />
                            <span class="size-2.5 rounded-full bg-border-strong" />
                            <span class="ml-2 font-mono text-[11px] text-muted-foreground">claude · mcp: tidepool</span>
                        </figcaption>
                        <ol class="flex flex-col gap-4 overflow-x-auto p-5 font-mono text-[12.5px] leading-6">
                            <li v-for="(line, i) in session" :key="i" class="min-w-0">
                                <div v-if="line.kind === 'user'" class="flex gap-2 text-foreground">
                                    <span class="text-subtle-foreground">›</span>
                                    <span>{{ line.text }}</span>
                                </div>
                                <div v-else-if="line.kind === 'call'" class="flex flex-col">
                                    <div class="flex gap-2">
                                        <span class="text-brand-text">⏺</span>
                                        <span class="text-foreground"
                                            >tidepool.{{ line.tool
                                            }}<span class="text-muted-foreground">({{ line.args }})</span></span
                                        >
                                    </div>
                                    <div class="flex gap-2 pl-5">
                                        <span class="text-subtle-foreground">⎿</span>
                                        <span :class="line.error ? 'text-warning' : 'text-muted-foreground'">{{
                                            line.result
                                        }}</span>
                                    </div>
                                </div>
                                <div v-else class="flex gap-2 text-foreground">
                                    <span class="text-brand-text">⏺</span>
                                    <span>{{ line.text }}</span>
                                </div>
                            </li>
                        </ol>
                    </figure>
                </div>
            </section>

            <!-- CTA -->
            <section class="relative overflow-hidden">
                <div
                    class="pointer-events-none absolute inset-0 bg-dots [mask-image:radial-gradient(ellipse_at_center,black,transparent_70%)]"
                    aria-hidden="true"
                />
                <div
                    class="relative mx-auto flex max-w-3xl flex-col items-center gap-6 px-4 py-24 text-center sm:px-6 lg:py-32"
                >
                    <h2 class="text-3xl font-medium tracking-tight text-foreground sm:text-5xl">
                        Build in a weekend.
                        <span class="block text-brand-text sm:inline">Keep the files.</span>
                    </h2>
                    <p class="max-w-xl leading-7 text-muted-foreground">
                        Tidepool runs on your own server. Each project is a Turso file you can copy, back up or move.
                        Create a project and get a database, APIs and an MCP server in seconds.
                    </p>
                    <div class="flex flex-wrap justify-center gap-3">
                        <Button size="lg" as-child>
                            <Link :href="startHref">{{ startLabel }}</Link>
                        </Button>
                        <Button size="lg" variant="outline" as-child>
                            <Link href="/docs/self-hosting">Self-hosting guide</Link>
                        </Button>
                    </div>
                </div>
            </section>
        </main>

        <MarketingFooter />
    </div>
</template>
