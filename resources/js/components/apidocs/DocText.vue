<script setup lang="ts">
import { computed } from 'vue';
import { renderMarkdown } from '@/lib/markdown';
import { cn } from '@/lib/utils';

const props = defineProps<{ source: string; class?: string }>();
const html = computed(() => renderMarkdown(props.source).html);
</script>

<template>
    <!-- eslint-disable-next-line vue/no-v-html -->
    <div
        :class="
            cn(
                'text-[15px] leading-7 text-foreground/75',
                '[&_p+p]:mt-3 [&_p+ul]:mt-3 [&_ul+p]:mt-3 [&_ul]:list-disc [&_ul]:pl-5 [&_li+li]:mt-1.5 [&_li::marker]:text-subtle-foreground',
                '[&_strong]:font-medium [&_strong]:text-foreground [&_a]:text-brand-text [&_a]:underline [&_a]:underline-offset-4',
                '[&_:not(pre)>code]:rounded [&_:not(pre)>code]:border [&_:not(pre)>code]:bg-muted [&_:not(pre)>code]:px-1 [&_:not(pre)>code]:py-px [&_:not(pre)>code]:font-mono [&_:not(pre)>code]:text-[12px] [&_:not(pre)>code]:text-foreground',
                '[&_table]:mt-4 [&_table]:block [&_table]:max-w-full [&_table]:overflow-x-auto [&_table]:w-full [&_table]:border-collapse [&_table]:text-[13px] [&_th]:border-b [&_th]:px-3 [&_th]:py-1.5 [&_th]:text-left [&_th]:text-xs [&_th]:font-medium [&_th]:text-muted-foreground [&_td]:border-b [&_td]:px-3 [&_td]:py-1.5 [&_td]:align-top [&_td]:text-foreground/80 [&_td:first-child]:font-mono [&_td:first-child]:text-xs [&_th:first-child]:pl-0 [&_td:first-child]:pl-0',
                '[&_.code-block]:relative [&_.code-block]:mt-3 [&_pre]:overflow-x-auto [&_pre]:rounded-lg [&_pre]:border [&_pre]:bg-code [&_pre]:p-3 [&_pre]:font-mono [&_pre]:text-xs [&_pre]:leading-5 [&_.code-copy]:hidden [&_.code-lang]:hidden',
                props.class,
            )
        "
        v-html="html"
    />
</template>
