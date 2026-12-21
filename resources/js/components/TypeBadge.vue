<script setup lang="ts">
import { computed } from 'vue';
import type { Column } from '@/types';
import { cn } from '@/lib/utils';

const props = defineProps<{ column?: Pick<Column, 'kind' | 'type' | 'dimensions'>; type?: string; class?: string }>();

const label = computed(() => {
    const c = props.column;
    if (!c) return props.type ?? '';
    if (c.kind === 'vector') return `vector(${c.dimensions ?? '?'})`;
    return c.kind;
});

const tone = computed(() => {
    const k = props.column?.kind ?? props.type;
    switch (k) {
        case 'vector':
            return 'text-[#bf9bff] border-[#bf9bff]/25 bg-[#bf9bff]/8';
        case 'json':
            return 'text-warning border-warning/25 bg-warning/8';
        case 'integer':
        case 'real':
        case 'numeric':
            return 'text-info border-info/25 bg-info/8';
        case 'boolean':
            return 'text-brand-text border-brand/25 bg-brand/8';
        case 'datetime':
        case 'date':
        case 'uuid':
            return 'text-[#5eead4] border-[#5eead4]/20 bg-[#5eead4]/6';
        default:
            return 'text-muted-foreground border-border-strong bg-secondary';
    }
});
</script>

<template>
    <span
        :class="cn('inline-flex h-4 items-center rounded border px-1 font-mono text-[10px] leading-none font-normal', tone, props.class)"
        >{{ label }}</span
    >
</template>
