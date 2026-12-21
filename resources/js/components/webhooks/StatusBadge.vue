<script setup lang="ts">
import { computed } from 'vue';
import { cn } from '@/lib/utils';

const props = defineProps<{ code: number | null | undefined }>();

const tone = computed(() => {
    const c = props.code;
    if (c === null || c === undefined) return 'border-destructive/30 bg-destructive/10 text-destructive';
    if (c >= 200 && c < 300) return 'border-brand/30 bg-brand/10 text-brand-text';
    if (c >= 300 && c < 400) return 'border-warning/30 bg-warning/10 text-warning';
    return 'border-destructive/30 bg-destructive/10 text-destructive';
});
</script>

<template>
    <span :class="cn('inline-flex h-5 items-center rounded border px-1.5 font-mono text-[11px] tabular-nums', tone)">
        {{ code ?? 'error' }}
    </span>
</template>
