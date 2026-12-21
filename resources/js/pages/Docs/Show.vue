<script setup lang="ts">
import { Head, router } from '@inertiajs/vue3';
import { Check, Copy, FileText, Menu } from '@lucide/vue';
import { computed, nextTick, onMounted, ref, watch } from 'vue';
import Markdown from '@/components/Markdown.vue';
import DepthContours from '@/components/marketing/DepthContours.vue';
import MarketingFooter from '@/components/MarketingFooter.vue';
import MarketingHeader from '@/components/MarketingHeader.vue';
import DocsNav from '@/components/docs/DocsNav.vue';
import DocsToc from '@/components/docs/DocsToc.vue';
import DocsTocCollapsible from '@/components/docs/DocsTocCollapsible.vue';
import LlmInstructions from '@/components/docs/LlmInstructions.vue';
import { docHref, groupPages, type DocPage } from '@/components/docs/docs';
import { Button } from '@/components/ui/button';
import { Sheet, SheetContent, SheetTitle } from '@/components/ui/sheet';
import { useCopy } from '@/composables/useCopy';
import { useScrollSpy } from '@/composables/useScrollSpy';
import type { TocEntry } from '@/lib/markdown';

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
const mobileNav = ref(false);
const article = ref<HTMLElement>();
const { activeId, observe: observeHeadings } = useScrollSpy(article, { rootMargin: '-72px 0px -65% 0px' });

function scrollToHash() {
    if (location.hash) document.getElementById(decodeURIComponent(location.hash.slice(1)))?.scrollIntoView();
}

watch(toc, () => nextTick(observeHeadings));
watch(
    () => props.slug,
    () => {
        toc.value = [];
        nextTick(scrollToHash);
    },
);
onMounted(() => nextTick(() => (observeHeadings(), scrollToHash())));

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
}

const { copy, copied } = useCopy();
const markdownUrl = computed(() => `${props.base}/docs/${props.slug}.md`);
</script>

<template>
    <Head :title="page ? `${page.title} · Tidepool docs` : 'Docs · Tidepool'" />
    <div class="relative min-h-dvh bg-background">
        <div
            class="pointer-events-none absolute inset-x-0 top-0 h-[36rem] overflow-hidden mask-b-from-20%"
            aria-hidden="true"
        >
            <div class="absolute -top-44 -right-48 w-[36rem] opacity-60 lg:-top-72 lg:-right-40 lg:w-[56rem]"><DepthContours /></div>
        </div>

        <MarketingHeader wide>
            <template #menu>
                <Button
                    variant="ghost"
                    size="icon-sm"
                    class="lg:hidden"
                    aria-label="Open navigation"
                    @click="mobileNav = true"
                >
                    <Menu />
                </Button>
            </template>
        </MarketingHeader>

        <div class="shell relative flex max-w-none gap-12 xl:gap-16">
            <aside class="-ml-4 hidden w-60 shrink-0 lg:block">
                <div class="sticky top-14 max-h-[calc(100dvh-3.5rem)] overflow-y-auto py-12 pl-4 [scrollbar-color:transparent_transparent] hover:[scrollbar-color:var(--border-strong)_transparent]">
                    <DocsNav :groups="groups" :current="slug" />
                </div>
            </aside>

            <main class="min-w-0 flex-1 pt-10 pb-24 lg:pt-20 lg:pb-32">
                <template v-if="page && markdown">
                    <div ref="article" class="docs-article" @click="onClick">
                        <Markdown :key="`${slug}-head`" :source="parts.head" class="docs-head" />

                        <div class="mt-8 flex flex-wrap gap-x-6 gap-y-3 text-sm text-muted-foreground">
                            <button
                                type="button"
                                class="flex cursor-pointer items-center gap-2 hover:text-foreground"
                                @click="copy(markdown, 'Page copied as Markdown')"
                            >
                                <component :is="copied ? Check : Copy" class="size-4" /> Copy page
                            </button>
                            <a
                                :href="markdownUrl"
                                target="_blank"
                                rel="noreferrer"
                                class="flex items-center gap-2 hover:text-foreground"
                                ><FileText class="size-4" /> View as Markdown</a
                            >
                            <LlmInstructions :base="base" :slug="slug" />
                        </div>

                        <DocsTocCollapsible
                            v-if="toc.length"
                            :key="slug"
                            :items="toc"
                            class="mt-10 min-[90rem]:hidden"
                            @select="scrollToHeading"
                        />

                        <Markdown
                            v-if="parts.body"
                            :key="slug"
                            :source="parts.body"
                            class="docs-body"
                            @toc="toc = $event"
                        />
                    </div>

                    <nav aria-label="Pagination" class="mt-24 flex flex-wrap justify-between gap-8 border-t pt-8">
                        <Link v-if="prev" :href="docHref(prev.slug)" class="group">
                            <span class="text-sm text-muted-foreground">Previous</span>
                            <span
                                class="mt-1 block text-2xl font-medium tracking-tight transition-colors group-hover:text-brand-text"
                                >{{ prev.title }}</span
                            >
                        </Link>
                        <Link v-if="next" :href="docHref(next.slug)" class="group ml-auto text-right">
                            <span class="text-sm text-muted-foreground">Next</span>
                            <span
                                class="mt-1 block text-2xl font-medium tracking-tight transition-colors group-hover:text-brand-text"
                                >{{ next.title }}</span
                            >
                        </Link>
                    </nav>
                </template>

                <template v-else>
                    <h1 class="text-5xl font-semibold tracking-tight text-balance break-words lg:text-6xl">
                        There's no page called “{{ slug }}”
                    </h1>
                    <p class="mt-6 text-lg text-muted-foreground">It may have moved. These are the pages we have:</p>
                    <ul class="mt-12 border-t">
                        <li v-for="item in pages" :key="item.slug" class="border-b">
                            <Link
                                :href="docHref(item.slug)"
                                class="group grid gap-x-10 gap-y-1 py-4 md:grid-cols-[16rem_1fr] md:items-baseline"
                            >
                                <span class="text-lg font-medium tracking-tight group-hover:text-brand-text">{{
                                    item.title
                                }}</span>
                                <span class="text-muted-foreground">{{ item.summary }}</span>
                            </Link>
                        </li>
                    </ul>
                </template>
            </main>

            <aside v-if="page && toc.length" class="hidden w-52 shrink-0 min-[90rem]:block" aria-label="On this page">
                <div class="sticky top-14 max-h-[calc(100dvh-3.5rem)] overflow-y-auto py-12">
                    <DocsToc :items="toc" :active-id="activeId" @select="scrollToHeading" />
                </div>
            </aside>
        </div>

        <MarketingFooter wide />

        <Sheet v-model:open="mobileNav">
            <SheetContent side="left" class="w-80 gap-0 p-0">
                <SheetTitle class="flex h-14 shrink-0 items-center px-8 text-sm">Documentation</SheetTitle>
                <div class="overflow-y-auto px-8 pt-2 pb-8">
                    <DocsNav :groups="groups" :current="slug" @navigate="mobileNav = false" />
                </div>
            </SheetContent>
        </Sheet>
    </div>
</template>

<style scoped>
.docs-article :deep(.prose-tp) {
    font-size: 1.0625rem;
    line-height: 1.85rem;
}
/* Text keeps a readable line; code and tables use the whole column. */
.docs-article :deep(.prose-tp > :not(.code-block, .table-scroll)) {
    max-width: 52rem;
}
.docs-article :deep(.docs-head h1) {
    font-size: clamp(2.75rem, 5vw, 4.75rem);
    line-height: 1;
    letter-spacing: -0.04em;
    text-wrap: balance;
}
.docs-article :deep(.docs-head > p) {
    margin-top: 1.75rem;
    max-width: 44rem;
    font-size: 1.25rem;
    line-height: 2rem;
}
.docs-article :deep(.docs-body h2) {
    margin-top: 5rem;
    padding-top: 0;
    border-top: 0;
    font-size: 2rem;
    line-height: 2.5rem;
}
.docs-article :deep(.docs-body h3) {
    margin-top: 3rem;
    font-size: 1.25rem;
}
.docs-article :deep(.docs-body :is(h2, h3) > a::before) {
    content: '#';
    position: absolute;
    margin-left: -1em;
    color: var(--brand);
    opacity: 0;
    transition: opacity 150ms;
}
.docs-article :deep(.docs-body :is(h2, h3):hover > a::before) {
    opacity: 1;
}
.docs-article :deep(.prose-tp > :is(.code-block, .table-scroll, blockquote)) {
    margin-block: 1.75rem;
}
.docs-article :deep(table) {
    font-size: 0.9375rem;
}
.docs-article :deep(:is(th, td)) {
    padding: 0.75rem 1.5rem 0.75rem 0;
}
.docs-article :deep(.code-block pre) {
    border: 0;
    border-radius: 0.75rem;
    background: var(--background);
    padding: 1.5rem;
    font-size: 13.5px;
    line-height: 1.6rem;
}
.docs-article :deep(.code-block .code-copy) {
    top: 0.75rem;
    right: 0.75rem;
    border: 0;
    background: var(--accent);
    opacity: 1;
}
.docs-article :deep(.code-block .code-lang) {
    display: none;
}
</style>
