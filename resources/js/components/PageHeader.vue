<script setup lang="ts">
import { cn } from '@/lib/utils';

const props = defineProps<{
    title: string;
    description?: string;
    class?: string;
}>();
</script>

<template>
    <header :class="cn('flex flex-wrap items-end justify-between gap-4', props.class)">
        <div class="min-w-0">
            <div v-if="$slots.eyebrow" class="mb-1 label-xs"><slot name="eyebrow" /></div>
            <h1 class="truncate text-xl font-semibold tracking-tight text-foreground">{{ title }}</h1>
            <p v-if="description || $slots.description" class="mt-1 max-w-2xl text-sm text-muted-foreground">
                <slot name="description">{{ description }}</slot>
            </p>
        </div>
        <div v-if="$slots.default" class="flex shrink-0 items-center gap-2"><slot /></div>
    </header>
</template>
