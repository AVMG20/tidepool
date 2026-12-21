<script setup lang="ts">
import { Head, router } from '@inertiajs/vue3';
import {
    ArrowLeft,
    ArrowRight,
    BookOpen,
    Check,
    ChevronDown,
    Copy,
    FileQuestion,
    FileText,
    ListTree,
} from '@lucide/vue';
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import Markdown from '@/components/Markdown.vue';
import DocsHeader from '@/components/docs/DocsHeader.vue';
import DocsNav from '@/components/docs/DocsNav.vue';
import { docHref, groupPages, type DocPage } from '@/components/docs/docs';
import { Button } from '@/components/ui/button';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Sheet, SheetContent, SheetTitle } from '@/components/ui/sheet';
import { useCopy } from '@/composables/useCopy';
import type { TocEntry } from '@/lib/markdown';
import { cn } from '@/lib/utils';

const props = defineProps<{
    slug: string;
    pages: DocPage[];
    base: string;
    page?: DocPage | null;
    markdown?: string | null;
    prev?: DocPage | null;
    next?: DocPage | null;
}>();

const groups = computed(() => groupPages(props.pages));

/** The title and intro (everything before the first ## heading) and the sections after it. */
const parts = computed(() => {
    const src = props.markdown ?? '';
    const at = src.search(/^## /m);
    return at < 0 ? { head: src, body: '' } : { head: src.slice(0, at), body: src.slice(at) };
});

const toc = ref<TocEntry[]>([]);
const activeId = ref<string | null>(null);
const mobileNav = ref(false);
const mobileToc = ref(false);
const article = ref<HTMLElement>();
let observer: IntersectionObserver | null = null;

function observeHeadings() {
    observer?.disconnect();
    if (typeof IntersectionObserver === 'undefined' || !article.value) return;
    const headings = Array.from(article.value.querySelectorAll<HTMLElement>('h2[id], h3[id]'));
    activeId.value = headings[0]?.id ?? null;
    observer = new IntersectionObserver(
        (entries) => {
            const visible = entries
                .filter((e) => e.isIntersecting)
                .sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top);
            if (visible[0]) activeId.value = (visible[0].target as HTMLElement).id;
        },
        { rootMargin: '-72px 0px -65% 0px', threshold: 0 },
    );
    headings.forEach((h) => observer!.observe(h));
}

function scrollToHash() {
    if (location.hash) document.getElementById(decodeURIComponent(location.hash.slice(1)))?.scrollIntoView();
}

watch(toc, () => nextTick(observeHeadings));
watch(
    () => props.slug,
    () => {
        toc.value = [];
        mobileToc.value = false;
        nextTick(scrollToHash);
    },
);
onMounted(() => nextTick(() => (observeHeadings(), scrollToHash())));
onBeforeUnmount(() => observer?.disconnect());

/** Keeps links to other docs pages client-side; Markdown renders plain anchors. */
function onClick(e: MouseEvent) {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    const a = (e.target as HTMLElement).closest('a');
    if (!a) return;
    let url = a.getAttribute('href') ?? '';
    if (url.startsWith(`${props.base}/docs`)) url = url.slice(props.base.length);
    else if (a.target) return;
    if (url.startsWith('#')) {
        e.preventDefault();
        scrollToHeading(decodeURIComponent(url.slice(1)));
        return;
    }
    const raw = /\.(md|txt|js|json)(#|$)/.test(url) || url.startsWith('/sdk/') || url.startsWith('/api/');
    if (url.startsWith('/') && !url.startsWith('//') && !raw) {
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
    mobileToc.value = false;
}

const { copy, copied } = useCopy();
const markdownUrl = computed(() => `${props.base}/docs/${props.slug}.md`);
</script>

<template>
    <Head :title="page ? `${page.title} · Tidepool docs` : 'Docs · Tidepool'" />
    <div class="min-h-dvh bg-background">
        <DocsHeader :base="base" :slug="page ? slug : null" @menu="mobileNav = true" />

        <div class="flex">
            <aside class="hidden w-72 shrink-0 border-r lg:block" aria-label="Documentation">
                <div class="sticky top-14 h-[calc(100dvh-3.5rem)] overflow-y-auto px-6 py-8">
                    <DocsNav :groups="groups" :current="slug" />
                </div>
            </aside>

            <div class="flex min-w-0 flex-1 justify-center gap-12 px-5 sm:px-8 lg:px-12 xl:px-16">
                <main class="w-full max-w-3xl min-w-0 py-10 lg:py-14">
                    <template v-if="page && markdown">
                        <div class="mb-5 flex items-center justify-between gap-3">
                            <p class="text-sm font-medium text-brand-text">{{ page.group }}</p>
                            <div class="flex items-center">
                                <Button
                                    variant="outline"
                                    size="sm"
                                    class="rounded-r-none"
                                    @click="copy(markdown, 'Page copied as Markdown')"
                                >
                                    <component :is="copied ? Check : Copy" />
                                    Copy page
                                </Button>
                                <DropdownMenu>
                                    <DropdownMenuTrigger as-child>
                                        <Button
                                            variant="outline"
                                            size="icon-sm"
                                            class="-ml-px rounded-l-none"
                                            aria-label="More page actions"
                                        >
                                            <ChevronDown />
                                        </Button>
                                    </DropdownMenuTrigger>
                                    <DropdownMenuContent align="end" class="w-60">
                                        <DropdownMenuItem @select="copy(markdown, 'Page copied as Markdown')">
                                            <Copy /> Copy page as Markdown
                                        </DropdownMenuItem>
                                        <DropdownMenuItem as-child>
                                            <a :href="markdownUrl" target="_blank" rel="noreferrer"
                                                ><FileText /> View as Markdown</a
                                            >
                                        </DropdownMenuItem>
                                        <DropdownMenuItem @select="copy(markdownUrl, 'Link copied')">
                                            <BookOpen /> Copy Markdown link for agents
                                        </DropdownMenuItem>
                                    </DropdownMenuContent>
                                </DropdownMenu>
                            </div>
                        </div>

                        <div ref="article" class="docs-article" @click="onClick">
                            <Markdown :key="`${slug}-head`" :source="parts.head" class="docs-head" />

                            <div v-if="toc.length" class="mt-8 rounded-lg border bg-card/60 xl:hidden">
                                <button
                                    type="button"
                                    class="flex w-full items-center gap-2 px-4 py-3 text-sm font-medium text-foreground"
                                    :aria-expanded="mobileToc"
                                    @click="mobileToc = !mobileToc"
                                >
                                    <ListTree class="size-4 text-muted-foreground" />
                                    On this page
                                    <ChevronDown
                                        :class="
                                            cn(
                                                'ml-auto size-4 text-muted-foreground transition-transform',
                                                mobileToc && 'rotate-180',
                                            )
                                        "
                                    />
                                </button>
                                <ul v-if="mobileToc" class="flex flex-col border-t px-4 py-3 text-sm">
                                    <li v-for="entry in toc" :key="entry.id">
                                        <a
                                            :href="`#${entry.id}`"
                                            :class="
                                                cn(
                                                    'block py-1 text-muted-foreground hover:text-foreground',
                                                    entry.depth === 3 && 'pl-4',
                                                )
                                            "
                                            @click.prevent="scrollToHeading(entry.id)"
                                            >{{ entry.text }}</a
                                        >
                                    </li>
                                </ul>
                            </div>

                            <Markdown
                                v-if="parts.body"
                                :key="slug"
                                :source="parts.body"
                                class="docs-body"
                                @toc="toc = $event"
                            />
                        </div>

                        <nav aria-label="Pagination" class="mt-16 grid gap-3 border-t pt-8 sm:grid-cols-2">
                            <Link
                                v-if="prev"
                                :href="docHref(prev.slug)"
                                class="group flex flex-col gap-1 rounded-lg border bg-card p-4 transition-colors hover:border-brand/50"
                            >
                                <span class="flex items-center gap-1 text-xs text-muted-foreground"
                                    ><ArrowLeft class="size-3" /> Previous</span
                                >
                                <span class="text-sm font-medium text-foreground group-hover:text-brand-text">{{
                                    prev.title
                                }}</span>
                            </Link>
                            <span v-else class="hidden sm:block" />
                            <Link
                                v-if="next"
                                :href="docHref(next.slug)"
                                class="group flex flex-col items-end gap-1 rounded-lg border bg-card p-4 text-right transition-colors hover:border-brand/50"
                            >
                                <span class="flex items-center gap-1 text-xs text-muted-foreground"
                                    >Next <ArrowRight class="size-3"
                                /></span>
                                <span class="text-sm font-medium text-foreground group-hover:text-brand-text">{{
                                    next.title
                                }}</span>
                            </Link>
                        </nav>

                        <p class="mt-10 text-xs text-muted-foreground">
                            Building with an agent? Point it at
                            <a
                                :href="`${base}/docs/llms.txt`"
                                class="font-mono text-brand-text underline-offset-4 hover:underline"
                                >{{ base }}/docs/llms.txt</a
                            >
                            or read this page as
                            <a :href="markdownUrl" class="text-brand-text underline-offset-4 hover:underline"
                                >Markdown</a
                            >.
                        </p>
                    </template>

                    <div v-else class="flex flex-col items-start gap-6 py-10">
                        <div
                            class="flex size-11 items-center justify-center rounded-lg border bg-surface-2 text-muted-foreground"
                        >
                            <FileQuestion class="size-5" />
                        </div>
                        <div class="flex flex-col gap-2">
                            <h1 class="text-2xl font-semibold tracking-tight">There's no page called “{{ slug }}”</h1>
                            <p class="text-sm text-muted-foreground">It may have moved. These are the pages we have:</p>
                        </div>
                        <ul class="grid w-full gap-2 sm:grid-cols-2">
                            <li v-for="item in pages" :key="item.slug">
                                <Link
                                    :href="docHref(item.slug)"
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

                <aside v-if="page && toc.length" class="hidden w-56 shrink-0 xl:block" aria-label="On this page">
                    <div class="sticky top-14 flex max-h-[calc(100dvh-3.5rem)] flex-col gap-3 overflow-y-auto py-14">
                        <span class="text-xs font-semibold text-foreground">On this page</span>
                        <ul class="flex flex-col border-l text-[13px]">
                            <li v-for="entry in toc" :key="entry.id">
                                <a
                                    :href="`#${entry.id}`"
                                    :class="
                                        cn(
                                            '-ml-px block border-l py-1 leading-5 text-muted-foreground transition-colors hover:text-foreground',
                                            entry.depth === 3 ? 'pl-6' : 'pl-3',
                                            activeId === entry.id
                                                ? 'border-brand text-foreground'
                                                : 'border-transparent',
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
        </div>

        <Sheet v-model:open="mobileNav">
            <SheetContent side="left" class="w-80 gap-0 p-0">
                <SheetTitle class="flex h-14 items-center border-b px-6 text-sm">Documentation</SheetTitle>
                <div class="overflow-y-auto px-6 py-6">
                    <DocsNav :groups="groups" :current="slug" @navigate="mobileNav = false" />
                </div>
            </SheetContent>
        </Sheet>
    </div>
</template>

<style scoped>
.docs-article :deep(.prose-tp) {
    font-size: 1rem;
    line-height: 1.75rem;
}
.docs-article :deep(.docs-head h1) {
    font-size: 2.25rem;
    line-height: 2.5rem;
    margin-bottom: 1rem;
}
.docs-article :deep(.docs-head p) {
    font-size: 1.125rem;
    line-height: 1.875rem;
    color: var(--muted-foreground);
}
.docs-article :deep(.docs-body h2) {
    margin-top: 3.5rem;
    padding-top: 0;
    border-top: 0;
    font-size: 1.5rem;
    line-height: 2rem;
}
.docs-article :deep(.docs-body > h2:first-child) {
    margin-top: 2.5rem;
}
.docs-article :deep(.docs-body h3) {
    margin-top: 2.25rem;
    font-size: 1.125rem;
}
.docs-article :deep(.docs-body :is(h2, h3) > a) {
    position: relative;
}
.docs-article :deep(.docs-body :is(h2, h3) > a::before) {
    content: '#';
    position: absolute;
    left: -1.1em;
    color: var(--brand);
    opacity: 0;
    transition: opacity 150ms;
}
.docs-article :deep(.docs-body :is(h2, h3):hover > a::before) {
    opacity: 1;
}
.docs-article :deep(.docs-body :is(h2, h3) + p) {
    margin-top: 0.75rem;
}
.docs-article :deep(.code-block) {
    margin-top: 1.25rem;
    margin-bottom: 1.25rem;
}
.docs-article :deep(.code-block pre) {
    border-radius: 0.75rem;
    padding: 1.25rem;
    font-size: 13.5px;
}
.docs-article :deep(.code-block .code-copy) {
    opacity: 1;
    top: 0.6rem;
    right: 0.6rem;
}
.docs-article :deep(.code-block .code-lang) {
    top: 0.85rem;
    right: 4.5rem;
}
</style>
