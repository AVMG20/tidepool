<script setup lang="ts">
import { Head, usePage } from '@inertiajs/vue3';
import { ArrowRight } from '@lucide/vue';
import { computed } from 'vue';
import CodeBlock from '@/components/CodeBlock.vue';
import MarketingFooter from '@/components/MarketingFooter.vue';
import MarketingHeader from '@/components/MarketingHeader.vue';
import PoolMap from '@/components/marketing/PoolMap.vue';
import { Button } from '@/components/ui/button';
import { highlight } from '@/lib/highlight';
import { claudeMcp } from '@/lib/snippets';
import type { SharedProps } from '@/types';

const page = usePage<SharedProps>();
const start = computed(() =>
    page.props.auth?.user
        ? { href: '/projects', label: 'Open dashboard' }
        : { href: '/register', label: 'Start your project' },
);
const origin = typeof window === 'undefined' ? 'https://your-tidepool.example.com' : window.location.origin;

const parts = [
    {
        name: 'Database',
        href: '/docs/rest',
        text: 'Each project is its own Turso file, with writes that run concurrently. Every table gets a REST API.',
        code: `tp.from('posts')\n  .select('id,title')\n  .eq('public', true)`,
    },
    {
        name: 'Vector search',
        href: '/docs/rest#vector-search',
        text: 'Embeddings are a column type, so they sit in the row they describe.',
        code: `tp.from('docs')\n  .nearest('embedding', vector, { k: 5 })`,
    },
    {
        name: 'Auth',
        href: '/docs/auth',
        text: 'Passwords or OAuth. Give a table an owner column and people only see their own rows.',
        code: `tp.auth.signUp({ email, password })`,
    },
    {
        name: 'Storage',
        href: '/docs/storage',
        text: 'Public and private buckets. Ask for an image at any size and the result is cached.',
        code: `tp.storage.from('avatars').getPublicUrl(\n  'me.png', { transform: { width: 256 } })`,
    },
    {
        name: 'Realtime',
        href: '/docs/realtime',
        text: 'Row changes, broadcast and presence share one WebSocket.',
        code: `tp.channel('chat')\n  .on('change', { table: 'messages', event: '*' }, render)\n  .subscribe()`,
    },
    {
        name: 'Go functions',
        href: '/docs/functions',
        text: 'Endpoints, table hooks, queued jobs and cron. Saving one deploys it.',
        code: `tp.functions.invoke('checkout', {\n  body: { cart },\n})`,
    },
];

const hook = `func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	post, err := ctx.DB.First(
		"SELECT public FROM posts WHERE id = ?",
		w.New["post_id"])
	if err != nil {
		return err
	}
	if post == nil || post["public"] != int64(1) {
		return tidepool.Reject(422, "comments need a public post")
	}
	return nil
}`;

const selfHost = `git clone https://github.com/AVMG20/tidepool && cd tidepool
TIDEPOOL_ADMIN_EMAILS=you@example.com docker compose up -d`;
</script>

<template>
    <Head title="Tidepool: a whole backend in one small pool" />
    <div class="min-h-dvh bg-background">
        <MarketingHeader />

        <main>
            <section class="relative -mt-14 overflow-hidden pt-14">
                <div
                    class="mx-auto grid max-w-7xl items-center gap-16 px-4 pt-14 pb-24 sm:px-6 lg:min-h-[calc(100svh-3.5rem)] lg:grid-cols-[1fr_1.1fr] lg:gap-8 lg:py-12"
                >
                    <div class="relative z-10">
                        <h1
                            class="text-6xl leading-[0.95] font-semibold tracking-[-0.045em] text-balance sm:text-7xl xl:text-8xl"
                        >
                            A whole backend in one small pool
                        </h1>
                        <p class="mt-8 max-w-md text-lg leading-8 text-foreground/80">
                            Tidepool is one Go binary you host yourself. Every project is a single database file with
                            auth, storage, realtime and functions around it, and your coding agent can build all of it.
                        </p>
                        <div class="mt-10 flex flex-wrap items-center gap-x-6 gap-y-4">
                            <Button size="lg" as-child>
                                <Link :href="start.href">{{ start.label }}</Link>
                            </Button>
                            <Link href="/docs" class="group inline-flex items-center gap-1.5 text-sm font-medium">
                                Read the docs
                                <ArrowRight class="size-4 transition-transform group-hover:translate-x-0.5" />
                            </Link>
                        </div>
                    </div>
                    <PoolMap class="xl:-mr-16" />
                </div>
                <div class="pointer-events-none absolute inset-x-0 bottom-0 h-40 bg-linear-to-t from-background" />
            </section>

            <section aria-labelledby="parts-heading">
                <div class="mx-auto max-w-7xl px-4 py-24 sm:px-6 lg:py-32">
                    <h2
                        id="parts-heading"
                        class="max-w-3xl text-4xl font-semibold tracking-tight text-balance sm:text-5xl"
                    >
                        One client for everything in it
                    </h2>
                    <p class="mt-5 max-w-2xl text-lg leading-8 text-muted-foreground">
                        Your install serves the client at
                        <a
                            href="/sdk/tidepool.js"
                            class="font-mono text-[0.9em] text-foreground underline decoration-brand underline-offset-4"
                            >/sdk/tidepool.js</a
                        >. It has types and no dependencies.
                    </p>
                    <ul class="mt-16 border-t">
                        <li
                            v-for="p in parts"
                            :key="p.name"
                            class="grid gap-x-10 gap-y-3 border-b py-7 lg:grid-cols-[13rem_1fr_1.35fr] lg:items-baseline"
                        >
                            <h3 class="text-2xl font-medium tracking-tight">
                                <Link :href="p.href" class="transition-colors hover:text-brand-text">{{ p.name }}</Link>
                            </h3>
                            <p class="max-w-md leading-7 text-muted-foreground">{{ p.text }}</p>
                            <pre
                                class="font-mono text-[13px] leading-6 break-words whitespace-pre-wrap"
                            ><code class="hljs" v-html="highlight(p.code, 'typescript')" /></pre>
                        </li>
                    </ul>
                    <p class="mt-8 text-muted-foreground">
                        You also get <Link href="/docs/webhooks" class="text-link">signed webhooks</Link>,
                        <Link href="/docs/backups" class="text-link">backups</Link>,
                        <Link href="/docs/logs" class="text-link">request logs</Link> and an OpenAPI spec for each
                        project.
                    </p>
                </div>
            </section>

            <!-- The deep end stays dark in both themes. -->
            <div class="deep dark bg-background text-foreground">
                <section
                    aria-labelledby="agents-heading"
                    class="mx-auto grid max-w-7xl gap-14 px-4 py-24 sm:px-6 lg:grid-cols-[1fr_1.35fr] lg:gap-16 lg:py-36"
                >
                    <div>
                        <h2 id="agents-heading" class="text-4xl font-semibold tracking-tight text-balance sm:text-5xl">
                            Say the rule. Your agent writes it.
                        </h2>
                        <p class="mt-6 max-w-md text-lg leading-8 text-muted-foreground">
                            Tables, functions, users, buckets and logs are all MCP tools. Rules are plain Go that runs
                            before a row is saved, so you can read them and the agent can test them.
                        </p>
                        <CodeBlock
                            class="mt-10"
                            :code="claudeMcp(`${origin}/mcp/<ref>`, 'tp_sk_...')"
                            language="bash"
                            title="Connect Claude Code"
                        />
                        <Link href="/docs/mcp" class="text-link mt-6 inline-block"
                            >Other agents and the full tool list</Link
                        >
                    </div>

                    <figure class="min-w-0">
                        <blockquote class="text-2xl leading-snug font-medium tracking-tight text-balance sm:text-3xl">
                            “Add comments to posts, but only allow them on public posts.”
                        </blockquote>
                        <ol
                            class="mt-10 flex flex-col gap-8 border-l border-brand/40 pl-6 font-mono text-[13px] leading-6 sm:pl-8"
                        >
                            <li class="step">
                                <p>create_table</p>
                                <p class="text-muted-foreground">comments: post_id → posts.id, body text</p>
                            </li>
                            <li class="step">
                                <p>create_function</p>
                                <p class="text-muted-foreground">guard-comments, on comments before_insert</p>
                                <pre
                                    class="mt-4 overflow-x-auto text-[12.5px] [tab-size:3]"
                                    tabindex="0"
                                    aria-label="The hook the agent wrote"
                                ><code class="hljs" v-html="highlight(hook, 'go')" /></pre>
                            </li>
                            <li class="step">
                                <p>insert_rows</p>
                                <p class="text-muted-foreground">a comment on a private post, to check the rule</p>
                                <p class="mt-2 text-warning">422 comments need a public post</p>
                            </li>
                        </ol>
                    </figure>
                </section>

                <section aria-labelledby="host-heading" class="mx-auto max-w-7xl px-4 pb-24 sm:px-6 lg:pb-36">
                    <div class="grid items-end gap-10 border-t pt-16 lg:grid-cols-2 lg:gap-20 lg:pt-20">
                        <div>
                            <h2
                                id="host-heading"
                                class="text-4xl font-semibold tracking-tight text-balance sm:text-5xl"
                            >
                                Keep it on your own server
                            </h2>
                            <p class="mt-6 max-w-md text-lg leading-8 text-muted-foreground">
                                All the data lives in one folder, and you can download any project’s database as a
                                single file.
                            </p>
                        </div>
                        <div class="min-w-0">
                            <CodeBlock :code="selfHost" language="bash" title="Run Tidepool with Docker" />
                            <div class="mt-6 flex flex-wrap items-center gap-x-6 gap-y-4">
                                <Button size="lg" as-child>
                                    <Link :href="start.href">{{ start.label }}</Link>
                                </Button>
                                <Link href="/docs/self-hosting" class="text-link">Self-hosting guide</Link>
                            </div>
                        </div>
                    </div>
                </section>
            </div>
        </main>

        <MarketingFooter />
    </div>
</template>

<style scoped>
.deep {
    --background: #06201a;
    --border: #1c4338;
    --border-strong: #2b5c4e;
    --code-bg: #041813;
    --accent: #12372d;
    --muted-foreground: #a3bfb4;
    --code-comment: #7f9c91;
}
.text-link {
    color: var(--foreground);
    text-decoration: underline;
    text-decoration-color: var(--brand);
    text-underline-offset: 4px;
}
.text-link:hover {
    text-decoration-thickness: 2px;
}
.step {
    position: relative;
}
.step::before {
    content: '';
    position: absolute;
    top: 0.5rem;
    left: calc(-1.5rem - 4.5px);
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: var(--brand);
}
@media (min-width: 640px) {
    .step::before {
        left: calc(-2rem - 4.5px);
    }
}
</style>
