<script setup lang="ts">
import { Head, router } from '@inertiajs/vue3';
import { ArrowLeft, ArrowRight, BookOpen, FileQuestion, Menu } from '@lucide/vue';
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import Markdown from '@/components/Markdown.vue';
import MarketingFooter from '@/components/MarketingFooter.vue';
import MarketingHeader from '@/components/MarketingHeader.vue';
import { Button } from '@/components/ui/button';
import { Sheet, SheetContent, SheetTitle } from '@/components/ui/sheet';
import type { TocEntry } from '@/lib/markdown';
import { cn } from '@/lib/utils';

const props = defineProps<{ page?: string | null }>();

interface DocLink {
    slug: string;
    title: string;
}

const groups: { label: string; items: DocLink[] }[] = [
    {
        label: 'Start',
        items: [
            { slug: 'getting-started', title: 'Getting started' },
            { slug: 'tokens', title: 'Tokens & scopes' },
        ],
    },
    {
        label: 'Client',
        items: [
            { slug: 'js-client', title: 'JS client' },
            { slug: 'rest', title: 'REST API' },
        ],
    },
    {
        label: 'Product',
        items: [
            { slug: 'auth', title: 'Auth' },
            { slug: 'storage', title: 'Storage & image transforms' },
            { slug: 'realtime', title: 'Realtime' },
            { slug: 'functions', title: 'Go functions & hooks' },
            { slug: 'hooks', title: 'Table hooks' },
            { slug: 'webhooks', title: 'Webhooks' },
        ],
    },
    {
        label: 'Agents',
        items: [{ slug: 'mcp', title: 'MCP & agents' }],
    },
    {
        label: 'Operate',
        items: [
            { slug: 'backups', title: 'Backups' },
            { slug: 'self-hosting', title: 'Self-hosting' },
        ],
    },
];

const files = import.meta.glob<string>('@docs/*.md', { query: '?raw', import: 'default', eager: true });
const sources: Record<string, string> = {};
for (const [path, content] of Object.entries(files)) {
    const slug = path.split('/').pop()!.replace(/\.md$/, '');
    sources[slug] = content;
}

const flat = groups.flatMap((g) => g.items.map((item) => ({ ...item, group: g.label })));

const slug = computed(() => {
    const s = (props.page ?? '').replace(/^\/+|\/+$/g, '').toLowerCase();
    return s || 'getting-started';
});
const current = computed(() => flat.find((d) => d.slug === slug.value) ?? null);
const source = computed(() => (current.value ? (sources[slug.value] ?? null) : null));

const toc = ref<TocEntry[]>([]);
watch(slug, () => {
    toc.value = [];
    nextTick(() => {
        if (location.hash) document.getElementById(decodeURIComponent(location.hash.slice(1)))?.scrollIntoView();
    });
});

/** The title and intro (everything before the first ## heading) and the sections after it. */
const parts = computed(() => {
    const src = source.value ?? '';
    const at = src.search(/^## /m);
    return at < 0 ? { head: src, body: '' } : { head: src.slice(0, at), body: src.slice(at) };
});

/** The ## headings with their ### children, for the table of contents at the top. */
const outline = computed(() => {
    const out: { entry: TocEntry; children: TocEntry[] }[] = [];
    for (const entry of toc.value) {
        if (entry.depth === 2 || !out.length) out.push({ entry, children: [] });
        else out[out.length - 1]!.children.push(entry);
    }
    return out;
});
const index = computed(() => flat.findIndex((d) => d.slug === slug.value));
const prev = computed(() => (index.value > 0 ? flat[index.value - 1] : null));
const next = computed(() => (index.value >= 0 && index.value < flat.length - 1 ? flat[index.value + 1] : null));

const href = (s: string) => (s === 'getting-started' ? '/docs' : `/docs/${s}`);

const activeId = ref<string | null>(null);
const mobileOpen = ref(false);
const article = ref<HTMLElement>();
let observer: IntersectionObserver | null = null;

function observeHeadings() {
    observer?.disconnect();
    if (typeof IntersectionObserver === 'undefined' || !article.value) return;
    const headings = Array.from(article.value.querySelectorAll<HTMLElement>('h2[id], h3[id]'));
    activeId.value = headings[0]?.id ?? null;
    observer = new IntersectionObserver(
        (entries) => {
            const visible = entries.filter((e) => e.isIntersecting).sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top);
            if (visible[0]) activeId.value = (visible[0].target as HTMLElement).id;
        },
        { rootMargin: '-72px 0px -65% 0px', threshold: 0 },
    );
    headings.forEach((h) => observer!.observe(h));
}

watch(toc, () => nextTick(observeHeadings));
onMounted(() => {
    nextTick(observeHeadings);
    if (location.hash) {
        document.getElementById(decodeURIComponent(location.hash.slice(1)))?.scrollIntoView();
    }
});
onBeforeUnmount(() => observer?.disconnect());

/** Keeps internal links client-side; Markdown renders plain anchors. */
function onClick(e: MouseEvent) {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    const a = (e.target as HTMLElement).closest('a');
    if (!a || a.target) return;
    const url = a.getAttribute('href') ?? '';
    if (url.startsWith('#')) {
        const el = document.getElementById(decodeURIComponent(url.slice(1)));
        if (el) {
            e.preventDefault();
            el.scrollIntoView({ behavior: 'smooth', block: 'start' });
            history.replaceState(history.state, '', url);
        }
        return;
    }
    if (url.startsWith('/') && !url.startsWith('//') && !url.startsWith('/sdk/') && !url.startsWith('/api/')) {
        e.preventDefault();
        router.visit(url);
    }
}

function scrollToHeading(id: string) {
    const el = document.getElementById(id);
    if (!el) return;
    el.scrollIntoView({ behavior: 'smooth', block: 'start' });
    history.replaceState(history.state, '', `#${id}`);
    activeId.value = id;
}
</script>

<template>
    <Head :title="current ? `${current.title} · Tidepool docs` : 'Docs · Tidepool'" />
    <div class="flex min-h-dvh flex-col bg-background">
        <MarketingHeader />

        <div class="mx-auto flex w-full max-w-7xl flex-1 gap-10 px-4 sm:px-6">
            <!-- Sidebar -->
            <aside class="hidden w-56 shrink-0 lg:block" aria-label="Documentation">
                <nav class="sticky top-14 flex max-h-[calc(100dvh-3.5rem)] flex-col gap-6 overflow-y-auto py-8 pr-2">
                    <div v-for="group in groups" :key="group.label" class="flex flex-col gap-1">
                        <span class="mb-1 label-xs">{{ group.label }}</span>
                        <Link
                            v-for="item in group.items"
                            :key="item.slug"
                            :href="href(item.slug)"
                            :aria-current="item.slug === slug ? 'page' : undefined"
                            :class="
                                cn(
                                    '-ml-px border-l py-1 pl-3 text-sm text-muted-foreground transition-colors hover:border-border-strong hover:text-foreground',
                                    item.slug === slug && 'border-brand font-medium text-foreground hover:border-brand',
                                )
                            "
                        >
                            {{ item.title }}
                        </Link>
                    </div>
                </nav>
            </aside>

            <!-- Content -->
            <main class="min-w-0 flex-1 py-8 lg:py-10">
                <div class="mb-6 flex items-center gap-2 lg:hidden">
                    <Button variant="outline" size="sm" @click="mobileOpen = true"><Menu /> Menu</Button>
                    <span v-if="current" class="truncate text-sm text-muted-foreground">
                        {{ current.group }} / <span class="text-foreground">{{ current.title }}</span>
                    </span>
                </div>

                <template v-if="current && source">
                    <p class="mb-3 label-xs text-brand-text!">{{ current.group }}</p>
                    <div ref="article" class="docs-article max-w-3xl" @click="onClick">
                        <Markdown :key="`${slug}-head`" :source="parts.head" class="docs-head" />

                        <nav
                            v-if="outline.length"
                            aria-label="Table of contents"
                            class="mt-8 rounded-lg border bg-card/60 px-5 py-4 xl:hidden"
                        >
                            <ul class="columns-1 gap-x-10 text-sm sm:columns-2">
                                <li v-for="group in outline" :key="group.entry.id" class="break-inside-avoid py-1">
                                    <a
                                        :href="`#${group.entry.id}`"
                                        class="text-foreground/85 underline-offset-4 hover:text-brand-text hover:underline"
                                        @click.prevent="scrollToHeading(group.entry.id)"
                                        >{{ group.entry.text }}</a
                                    >
                                    <ul v-if="group.children.length" class="mt-1 flex flex-col gap-1 border-l pl-3">
                                        <li v-for="child in group.children" :key="child.id">
                                            <a
                                                :href="`#${child.id}`"
                                                class="text-[13px] text-muted-foreground underline-offset-4 hover:text-brand-text hover:underline"
                                                @click.prevent="scrollToHeading(child.id)"
                                                >{{ child.text }}</a
                                            >
                                        </li>
                                    </ul>
                                </li>
                            </ul>
                        </nav>

                        <Markdown v-if="parts.body" :key="slug" :source="parts.body" class="docs-body" @toc="toc = $event" />
                    </div>

                    <nav aria-label="Pagination" class="mt-16 grid max-w-3xl gap-3 border-t pt-8 sm:grid-cols-2">
                        <Link
                            v-if="prev"
                            :href="href(prev.slug)"
                            class="group flex flex-col gap-1 rounded-lg border bg-card p-4 transition-colors hover:border-border-strong"
                        >
                            <span class="flex items-center gap-1 text-xs text-muted-foreground"><ArrowLeft class="size-3" /> Previous</span>
                            <span class="text-sm font-medium text-foreground group-hover:text-brand-text">{{ prev.title }}</span>
                        </Link>
                        <span v-else class="hidden sm:block" />
                        <Link
                            v-if="next"
                            :href="href(next.slug)"
                            class="group flex flex-col items-end gap-1 rounded-lg border bg-card p-4 text-right transition-colors hover:border-border-strong"
                        >
                            <span class="flex items-center gap-1 text-xs text-muted-foreground">Next <ArrowRight class="size-3" /></span>
                            <span class="text-sm font-medium text-foreground group-hover:text-brand-text">{{ next.title }}</span>
                        </Link>
                    </nav>
                </template>

                <div v-else class="flex max-w-3xl flex-col items-start gap-6 py-10">
                    <div class="flex size-11 items-center justify-center rounded-lg border bg-surface-2 text-muted-foreground">
                        <FileQuestion class="size-5" />
                    </div>
                    <div class="flex flex-col gap-2">
                        <h1 class="text-2xl font-semibold tracking-tight">There's no page called “{{ slug }}”</h1>
                        <p class="text-sm text-muted-foreground">
                            It may have moved. These are the pages we have:
                        </p>
                    </div>
                    <ul class="grid w-full gap-2 sm:grid-cols-2">
                        <li v-for="item in flat" :key="item.slug">
                            <Link
                                :href="href(item.slug)"
                                class="flex items-center gap-3 rounded-lg border bg-card px-4 py-3 text-sm transition-colors hover:border-border-strong"
                            >
                                <BookOpen class="size-4 text-muted-foreground" />
                                <span class="flex flex-col">
                                    <span class="text-foreground">{{ item.title }}</span>
                                    <span class="text-xs text-muted-foreground">{{ item.group }}</span>
                                </span>
                            </Link>
                        </li>
                    </ul>
                </div>
            </main>

            <!-- On this page -->
            <aside v-if="current && toc.length" class="hidden w-52 shrink-0 xl:block" aria-label="On this page">
                <div class="sticky top-14 flex max-h-[calc(100dvh-3.5rem)] flex-col gap-2 overflow-y-auto py-10">
                    <span class="label-xs">On this page</span>
                    <ul class="flex flex-col border-l text-[13px]">
                        <li v-for="entry in toc" :key="entry.id">
                            <a
                                :href="`#${entry.id}`"
                                :class="
                                    cn(
                                        '-ml-px block border-l py-1 text-muted-foreground transition-colors hover:text-foreground',
                                        entry.depth === 3 ? 'pl-6' : 'pl-3',
                                        activeId === entry.id ? 'border-brand text-foreground' : 'border-transparent',
                                    )
                                "
                                @click.prevent="scrollToHeading(entry.id)"
                                >{{ entry.text }}</a
                            >
                        </li>
                    </ul>
                </div>
            </aside>
        </div>

        <MarketingFooter />

        <Sheet v-model:open="mobileOpen">
            <SheetContent side="left" class="w-72 gap-0 p-0">
                <SheetTitle class="flex h-14 items-center border-b px-5 text-sm">Documentation</SheetTitle>
                <nav aria-label="Documentation" class="flex flex-col gap-5 overflow-y-auto p-5">
                    <div v-for="group in groups" :key="group.label" class="flex flex-col gap-1">
                        <span class="mb-1 label-xs">{{ group.label }}</span>
                        <Link
                            v-for="item in group.items"
                            :key="item.slug"
                            :href="href(item.slug)"
                            :class="
                                cn(
                                    'rounded-md px-2 py-1.5 text-sm text-muted-foreground hover:bg-accent hover:text-foreground',
                                    item.slug === slug && 'bg-accent text-foreground',
                                )
                            "
                            @click="mobileOpen = false"
                        >
                            {{ item.title }}
                        </Link>
                    </div>
                </nav>
            </SheetContent>
        </Sheet>
    </div>
</template>

<style scoped>
/* Keep running text at a readable measure; code blocks and tables may use the full column. */
.docs-article :deep(:is(p, li, blockquote)) {
    max-width: 72ch;
}
.docs-article :deep(.docs-head h1) {
    margin-bottom: 0.75rem;
}
.docs-article :deep(.docs-head p) {
    font-size: 1.0625rem;
    line-height: 1.75rem;
    color: var(--muted-foreground);
}
/* The first section follows the table of contents, so it needs no divider. */
.docs-article :deep(.docs-body > h2:first-child) {
    margin-top: 2.5rem;
}
.docs-article :deep(.docs-body h2) {
    margin-top: 3.5rem;
}
.docs-article :deep(.docs-body h2 + p),
.docs-article :deep(.docs-body h3 + p) {
    margin-top: 0.75rem;
}
</style>
