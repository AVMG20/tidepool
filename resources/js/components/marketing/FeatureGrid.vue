<script setup lang="ts">
import { Bot, Check, Code2, Database, FolderOpen, Lock, MousePointer2, Network, Radio } from '@lucide/vue';

const emails = [
    ['maya.k@fastmail.com', 'devon_ops'],
    ['', ''],
    ['jules@proton.me', 'tide_rider'],
];

const apiTables = ['todos', 'posts', 'comments', 'documents', 'profiles'];

const changes = [
    { type: 'INSERT', table: 'messages', tone: 'text-brand-text' },
    { type: 'UPDATE', table: 'cursors', tone: 'text-info' },
    { type: 'DELETE', table: 'drafts', tone: 'text-destructive' },
];

const transcript = [
    { kind: 'call', text: 'list_tables()' },
    { kind: 'result', text: 'posts, comments, profiles' },
    { kind: 'call', text: 'create_function("guard-comments")' },
    { kind: 'result', text: 'v1 · hook comments.before_insert' },
    { kind: 'call', text: 'insert_rows("comments", …)' },
    { kind: 'error', text: '422 comments need a public post' },
];

// Points around the vector query; the highlighted ones are its nearest neighbours.
const points: [number, number, boolean][] = [
    [176, 84, true],
    [192, 70, true],
    [168, 62, false],
    [204, 92, true],
    [216, 58, false],
    [150, 98, false],
    [228, 82, false],
    [186, 110, false],
];
</script>

<template>
    <div class="grid gap-4 md:grid-cols-2 lg:grid-cols-4">
        <!-- Database on Turso -->
        <article
            class="group relative flex min-h-[25rem] flex-col overflow-hidden rounded-xl border bg-surface p-6 md:col-span-2 lg:p-8"
        >
            <div class="relative z-10 flex max-w-[19rem] flex-col gap-3 sm:max-w-[50%] sm:pr-4">
                <h3 class="flex items-center gap-2 text-lg font-medium text-foreground">
                    <Database class="size-5 text-muted-foreground" :stroke-width="1.5" /> Turso Database
                </h3>
                <p class="text-muted-foreground">
                    Every project is <span class="text-foreground">its own Turso database</span>, the Rust rewrite of
                    SQLite. MVCC lets writes run concurrently, and vectors are a column type.
                </p>
            </div>
            <ul class="relative z-10 mt-auto flex flex-col gap-2 pt-8 text-sm text-foreground sm:max-w-[50%]">
                <li class="flex items-center gap-2">
                    <Check class="size-4 text-muted-foreground" /> One portable file per project
                </li>
                <li class="flex items-center gap-2">
                    <Check class="size-4 text-muted-foreground" /> Concurrent writes with MVCC
                </li>
                <li class="flex items-center gap-2">
                    <Check class="size-4 text-muted-foreground" /> Native vectors in F32_BLOB columns
                </li>
            </ul>
            <div
                class="pointer-events-none absolute inset-y-0 right-0 hidden w-1/2 items-center justify-center pr-4 sm:flex"
                aria-hidden="true"
            >
                <svg
                    viewBox="0 0 280 240"
                    class="h-auto max-h-72 w-full transition-transform duration-700 group-hover:scale-[1.02]"
                    fill="none"
                >
                    <rect
                        v-for="i in 4"
                        :key="i"
                        :x="40 + i * 7"
                        :y="12 + i * 7"
                        :width="200 - i * 14"
                        :height="216 - i * 14"
                        :rx="36 - i * 4"
                        stroke="var(--border)"
                    />
                    <g stroke="var(--border-strong)" stroke-width="6" stroke-linecap="round">
                        <ellipse cx="112" cy="74" rx="46" ry="14" />
                        <path d="M66 74v40c0 8 21 14 46 14s46-6 46-14V74" />
                        <path d="M66 114v40c0 8 21 14 46 14s46-6 46-14v-40" />
                    </g>
                    <path d="M84 150c8 3 18 5 28 5" stroke="var(--brand)" stroke-width="6" stroke-linecap="round" />
                    <g font-family="var(--font-mono)" font-size="9">
                        <rect
                            x="150"
                            y="132"
                            width="104"
                            height="20"
                            rx="10"
                            fill="var(--surface-2)"
                            stroke="var(--border-strong)"
                        />
                        <circle cx="162" cy="142" r="3" fill="var(--brand)" />
                        <text x="170" y="145" fill="var(--muted-foreground)">tx 41 · INSERT</text>
                        <rect
                            x="150"
                            y="158"
                            width="104"
                            height="20"
                            rx="10"
                            fill="var(--surface-2)"
                            stroke="var(--border-strong)"
                        />
                        <circle cx="162" cy="168" r="3" fill="var(--brand)" />
                        <text x="170" y="171" fill="var(--muted-foreground)">tx 42 · UPDATE</text>
                        <text x="152" y="194" fill="var(--subtle-foreground)">committed concurrently</text>
                    </g>
                    <circle cx="188" cy="84" r="30" stroke="var(--brand)" stroke-opacity=".35" stroke-dasharray="2 3" />
                    <circle cx="188" cy="84" r="3.2" fill="var(--foreground)" />
                    <circle
                        v-for="(p, i) in points"
                        :key="i"
                        :cx="p[0]"
                        :cy="p[1]"
                        :r="p[2] ? 2.6 : 1.8"
                        :fill="p[2] ? 'var(--brand)' : 'var(--subtle-foreground)'"
                    />
                    <text x="158" y="40" font-family="var(--font-mono)" font-size="9" fill="var(--brand-text)">
                        F32_BLOB(1536)
                    </text>
                </svg>
            </div>
        </article>

        <!-- Authentication -->
        <article class="relative flex min-h-[25rem] flex-col overflow-hidden rounded-xl border bg-surface">
            <div class="flex flex-col gap-3 p-6 lg:p-8">
                <h3 class="flex items-center gap-2 text-lg font-medium text-foreground">
                    <Lock class="size-5 text-muted-foreground" :stroke-width="1.5" /> Authentication
                </h3>
                <p class="text-muted-foreground">
                    <span class="text-foreground">Email sign ups and logins</span>. Users get a JWT, and your Go
                    functions decide what they may do.
                </p>
            </div>
            <div class="mt-auto -mr-10 -ml-6 grid grid-cols-2 gap-2 pb-6" aria-hidden="true">
                <template v-for="(row, r) in emails" :key="r">
                    <div
                        v-for="(cell, c) in row"
                        :key="c"
                        class="flex h-14 items-center justify-end overflow-hidden rounded-lg border bg-surface-2 px-3 font-mono text-[13px] whitespace-nowrap text-muted-foreground"
                        :class="r === 1 && 'blur-[3px]'"
                    >
                        <span v-if="cell">{{ cell }}</span>
                        <span v-else class="h-2 w-24 rounded bg-border-strong" />
                    </div>
                </template>
            </div>
        </article>

        <!-- Go functions & hooks -->
        <article class="relative flex min-h-[25rem] flex-col overflow-hidden rounded-xl border bg-surface">
            <div class="flex flex-col gap-3 p-6 lg:p-8">
                <h3 class="flex items-center gap-2 text-lg font-medium text-foreground">
                    <Code2 class="size-5 text-muted-foreground" :stroke-width="1.5" /> Go Functions
                </h3>
                <p class="text-muted-foreground">
                    HTTP endpoints and write hooks in <span class="text-foreground">plain Go, live on save</span>. Your
                    business rules sit next to your data.
                </p>
            </div>
            <div class="relative mt-auto flex flex-col gap-3 px-5 pb-6" aria-hidden="true">
                <div
                    class="self-start rounded-full border border-border-strong bg-surface-2 px-3 py-1 font-mono text-[11px] text-muted-foreground"
                >
                    hook <span class="text-foreground">comments</span> ·
                    <span class="text-brand-text">before_insert</span>
                </div>
                <pre
                    class="overflow-hidden rounded-lg border bg-code p-3 font-mono text-[11px] leading-5 text-muted-foreground [mask-image:linear-gradient(to_bottom,black_60%,transparent)]"
                ><span class="text-[var(--code-keyword)]">func</span> <span class="text-[var(--code-function)]">Hook</span>(ctx, w) <span class="text-[var(--code-keyword)]">error</span> {
  post, _ := ctx.DB.<span class="text-[var(--code-function)]">First</span>(
    <span class="text-[var(--code-string)]">"SELECT public FROM posts…"</span>)
  <span class="text-[var(--code-keyword)]">if</span> post[<span class="text-[var(--code-string)]">"public"</span>] != <span class="text-[var(--code-number)]">1</span> {
    <span class="text-[var(--code-keyword)]">return</span> tidepool.<span class="text-[var(--code-function)]">Reject</span>(<span class="text-[var(--code-number)]">422</span>, …)
  }
  <span class="text-[var(--code-keyword)]">return nil</span>
}</pre>
            </div>
        </article>

        <!-- Storage -->
        <article class="relative flex min-h-[25rem] flex-col overflow-hidden rounded-xl border bg-surface">
            <div class="flex flex-col gap-3 p-6 lg:p-8">
                <h3 class="flex items-center gap-2 text-lg font-medium text-foreground">
                    <FolderOpen class="size-5 text-muted-foreground" :stroke-width="1.5" /> Storage
                </h3>
                <p class="text-muted-foreground">
                    <span class="text-foreground">Store and serve files</span>, and resize images on the fly through a
                    cached transform URL.
                </p>
            </div>
            <div class="mt-auto flex flex-col gap-3 pb-6 pl-5" aria-hidden="true">
                <div
                    class="mr-4 self-start truncate rounded-full border border-border-strong bg-surface-2 px-3 py-1 font-mono text-[11px] text-muted-foreground"
                >
                    me.png<span class="text-brand-text">?width=256&amp;format=webp</span>
                </div>
                <div class="-mr-8 grid grid-cols-4 gap-2">
                    <div
                        v-for="i in 12"
                        :key="i"
                        class="flex aspect-square items-center justify-center rounded-lg border bg-surface-2 text-subtle-foreground"
                    >
                        <svg viewBox="0 0 24 24" class="size-6" fill="none" stroke="currentColor" stroke-width="1.5">
                            <template v-if="i <= 4">
                                <rect x="3" y="3" width="18" height="18" rx="2" />
                                <circle cx="9" cy="9" r="2" />
                                <path d="m21 15-3.1-3.1a2 2 0 0 0-2.8 0L6 21" />
                            </template>
                            <template v-else-if="i <= 8">
                                <path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z" />
                                <path d="M14 3v5h5" />
                            </template>
                            <template v-else>
                                <rect x="2" y="6" width="14" height="12" rx="2" />
                                <path d="m22 8-6 4 6 4z" />
                            </template>
                        </svg>
                    </div>
                </div>
            </div>
        </article>

        <!-- Realtime -->
        <article class="relative flex min-h-[25rem] flex-col overflow-hidden rounded-xl border bg-surface">
            <div
                class="absolute inset-0 bg-grid opacity-70 [mask-image:linear-gradient(to_bottom,transparent_25%,black)]"
                aria-hidden="true"
            />
            <div class="relative flex flex-col gap-3 p-6 lg:p-8">
                <h3 class="flex items-center gap-2 text-lg font-medium text-foreground">
                    <Radio class="size-5 text-muted-foreground" :stroke-width="1.5" /> Realtime
                </h3>
                <p class="text-muted-foreground">
                    Build multiplayer apps with <span class="text-foreground">row changes, broadcast and presence</span>
                    over one WebSocket.
                </p>
            </div>
            <div class="relative mt-auto h-52" aria-hidden="true">
                <div
                    class="absolute top-2 left-1/2 flex -translate-x-1/4 items-center gap-1 rounded-full border-2 border-border-strong bg-surface px-4 py-2"
                >
                    <span
                        v-for="i in 3"
                        :key="i"
                        class="size-2 animate-pulse rounded-full bg-muted-foreground"
                        :style="{ animationDelay: `${i * 150}ms` }"
                    />
                </div>
                <MousePointer2
                    class="absolute top-12 left-[18%] size-9 fill-surface text-muted-foreground"
                    :stroke-width="1.2"
                />
                <MousePointer2 class="absolute top-20 right-[14%] size-6 fill-surface text-brand" :stroke-width="1.2" />
                <ul class="absolute right-4 bottom-5 left-5 flex flex-col gap-1.5 font-mono text-[10px]">
                    <li
                        v-for="(c, i) in changes"
                        :key="c.type"
                        class="flex items-center gap-2 rounded-md border bg-surface-2/90 px-2 py-1 text-muted-foreground backdrop-blur"
                        :style="{ opacity: 1 - i * 0.25 }"
                    >
                        <span :class="c.tone">{{ c.type }}</span> {{ c.table }}
                    </li>
                </ul>
            </div>
        </article>

        <!-- Data APIs -->
        <article class="relative flex min-h-[25rem] flex-col overflow-hidden rounded-xl border bg-surface">
            <div class="flex flex-col gap-3 p-6 lg:p-8">
                <h3 class="flex items-center gap-2 text-lg font-medium text-foreground">
                    <Network class="size-5 text-muted-foreground" :stroke-width="1.5" /> Data APIs
                </h3>
                <p class="text-muted-foreground">
                    Instant <span class="text-foreground">REST APIs</span> for every table, with filters, vector search
                    and an OpenAPI spec.
                </p>
            </div>
            <ul class="mt-auto flex flex-col border-t border-dashed border-border-strong/70 pb-6" aria-hidden="true">
                <li
                    v-for="t in apiTables"
                    :key="t"
                    class="flex items-center gap-2 border-b border-dashed border-border-strong/70 py-2 pl-5"
                >
                    <span
                        class="flex items-center gap-1.5 rounded-md border bg-surface-2 px-2 py-0.5 text-[11px] text-muted-foreground"
                    >
                        <svg viewBox="0 0 16 16" class="size-3" fill="none" stroke="currentColor">
                            <rect x="2" y="3" width="12" height="10" rx="1.5" />
                            <path d="M2 7h12M6 7v6" />
                        </svg>
                        {{ t }}
                    </span>
                    <span
                        class="rounded-full border border-border-strong bg-surface px-2.5 py-0.5 font-mono text-[10px] whitespace-nowrap text-muted-foreground"
                    >
                        …/rest/v1/&lt;ref&gt;/<span class="text-foreground">{{ t }}</span>
                    </span>
                </li>
            </ul>
        </article>

        <!-- MCP & agents -->
        <article class="relative flex min-h-[25rem] flex-col overflow-hidden rounded-xl border bg-surface">
            <div class="flex flex-col gap-3 p-6 lg:p-8">
                <h3 class="flex items-center gap-2 text-lg font-medium text-foreground">
                    <Bot class="size-5 text-muted-foreground" :stroke-width="1.5" /> MCP for agents
                </h3>
                <p class="text-muted-foreground">
                    <span class="text-foreground">Every dashboard feature is an MCP tool</span>, so Claude Code or
                    Cursor can build and test your backend.
                </p>
            </div>
            <ol
                class="mt-auto -mr-6 ml-5 flex flex-col gap-1 rounded-tl-lg border-t border-l bg-code p-3 pb-6 font-mono text-[10.5px] leading-5"
                aria-hidden="true"
            >
                <li v-for="(line, i) in transcript" :key="i" class="truncate">
                    <template v-if="line.kind === 'call'">
                        <span class="text-brand-text">⏺</span> <span class="text-foreground">{{ line.text }}</span>
                    </template>
                    <span v-else class="pl-4" :class="line.kind === 'error' ? 'text-warning' : 'text-muted-foreground'"
                        >⎿ {{ line.text }}</span
                    >
                </li>
            </ol>
        </article>
    </div>
</template>
