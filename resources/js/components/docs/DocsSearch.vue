<script setup lang="ts">
import { router } from '@inertiajs/vue3';
import { Search } from '@lucide/vue';
import { ListboxContent, ListboxFilter, ListboxItem, ListboxRoot } from 'reka-ui';
import { computed, nextTick, onMounted, ref, watch } from 'vue';
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/components/ui/dialog';
import { type DocSection, excerpt, parseDocs, searchDocs, searchTerms } from '@/lib/docsSearch';
import { docHref } from './docs';

const open = defineModel<boolean>('open', { required: true });

const sections = ref<DocSection[]>([]);
const status = ref('Loading the docs…');
const query = ref('');
const list = ref<{ highlightFirstItem: () => void }>();

const terms = computed(() => searchTerms(query.value));
const results = computed(() => searchDocs(sections.value, terms.value));

onMounted(async () => {
    try {
        const response = await fetch('/llms-full.txt');
        if (!response.ok) throw new Error(response.statusText);
        sections.value = parseDocs(await response.text());
        status.value = 'Nothing matches. Try a shorter word.';
    } catch {
        status.value = 'The docs could not be loaded. Check your connection and reload the page.';
    }
});
watch(results, () => nextTick(() => list.value?.highlightFirstItem()));
watch(open, () => (query.value = ''));

/** Splits text on the search terms; every odd part is a match. */
function marked(text: string): string[] {
    if (!terms.value.length) return [text];
    const pattern = terms.value.map((t) => t.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('|');
    return text.split(new RegExp(`(${pattern})`, 'gi'));
}

function visit(section: DocSection) {
    open.value = false;
    router.visit(docHref(section.slug) + (section.id && `#${section.id}`));
}
</script>

<template>
    <Dialog v-model:open="open">
        <DialogContent
            :show-close-button="false"
            class="top-[12vh] translate-y-0 gap-0 overflow-hidden rounded-xl bg-background p-0 sm:max-w-2xl"
        >
            <DialogTitle class="sr-only">Search the docs</DialogTitle>
            <DialogDescription class="sr-only">Type to search, then use the arrow keys and Enter.</DialogDescription>
            <ListboxRoot ref="list" highlight-on-hover>
                <div class="flex items-center gap-3 border-b px-5">
                    <Search class="size-5 shrink-0 text-muted-foreground" />
                    <ListboxFilter
                        v-model="query"
                        auto-focus
                        placeholder="Search the docs"
                        aria-label="Search the docs"
                        class="h-16 w-full bg-transparent text-lg outline-none placeholder:text-muted-foreground"
                    />
                </div>
                <ListboxContent class="max-h-[min(30rem,60vh)] scroll-py-2 overflow-y-auto p-2">
                    <ListboxItem
                        v-for="s in results"
                        :key="`${s.slug}#${s.id}`"
                        :value="`${s.slug}#${s.id}`"
                        class="cursor-pointer rounded-lg px-3 py-2.5 outline-none data-[highlighted]:bg-brand/10"
                        @select="visit(s)"
                    >
                        <p class="flex items-baseline justify-between gap-4">
                            <span class="font-medium">
                                <template v-for="(part, i) in marked(s.heading)" :key="i">
                                    <mark v-if="i % 2" class="bg-transparent text-brand-text">{{ part }}</mark>
                                    <template v-else>{{ part }}</template>
                                </template>
                            </span>
                            <span v-if="s.id" class="shrink-0 text-xs text-muted-foreground">{{ s.page }}</span>
                        </p>
                        <p class="mt-0.5 truncate text-sm text-muted-foreground">
                            <template v-for="(part, i) in marked(excerpt(s.text, terms))" :key="i">
                                <mark v-if="i % 2" class="bg-transparent text-foreground">{{ part }}</mark>
                                <template v-else>{{ part }}</template>
                            </template>
                        </p>
                    </ListboxItem>
                    <p v-if="!results.length" role="status" class="px-3 py-10 text-center text-muted-foreground">
                        {{ status }}
                    </p>
                </ListboxContent>
            </ListboxRoot>
        </DialogContent>
    </Dialog>
</template>
