<script setup lang="ts">
import type { Component } from 'vue';
import { cn } from '@/lib/utils';

const props = defineProps<{
    icon?: Component;
    title: string;
    description?: string;
    class?: string;
    compact?: boolean;
}>();
</script>

<template>
    <div
        :class="
            cn(
                'flex flex-col items-center justify-center rounded-lg border border-dashed text-center',
                compact ? 'gap-2 px-4 py-8' : 'gap-3 px-6 py-14',
                props.class,
            )
        "
    >
        <div v-if="icon" class="flex size-10 items-center justify-center rounded-lg border bg-surface-2 text-muted-foreground">
            <component :is="icon" class="size-5" />
        </div>
        <div class="flex max-w-sm flex-col gap-1">
            <p class="text-sm font-medium text-foreground">{{ title }}</p>
            <p v-if="description || $slots.description" class="text-sm text-muted-foreground">
                <slot name="description">{{ description }}</slot>
            </p>
        </div>
        <div v-if="$slots.default" class="mt-1 flex flex-wrap items-center justify-center gap-2"><slot /></div>
    </div>
</template>
