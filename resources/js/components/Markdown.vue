<script setup lang="ts">
import { computed, watch } from 'vue';
import { toast } from 'vue-sonner';
import { renderMarkdown, type TocEntry } from '@/lib/markdown';
import { cn } from '@/lib/utils';

const props = defineProps<{ source: string; class?: string }>();
const emit = defineEmits<{ toc: [entries: TocEntry[]] }>();

const rendered = computed(() => renderMarkdown(props.source));
watch(rendered, (r) => emit('toc', r.toc), { immediate: true });

async function onClick(e: MouseEvent) {
    const btn = (e.target as HTMLElement).closest('.code-copy');
    if (!btn) return;
    const block = btn.closest<HTMLElement>('.code-block');
    const code = decodeURIComponent(block?.dataset.code ?? '');
    await navigator.clipboard.writeText(code).catch(() => undefined);
    btn.textContent = 'Copied';
    setTimeout(() => (btn.textContent = 'Copy'), 1200);
    toast.success('Copied to clipboard');
}
</script>

<template>
    <!-- eslint-disable-next-line vue/no-v-html -->
    <article :class="cn('prose-tp', props.class)" @click="onClick" v-html="rendered.html" />
</template>
