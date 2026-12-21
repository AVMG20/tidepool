<script setup lang="ts">
import { cn } from '@/lib/utils';

/** A labelled form row: label, control (default slot), hint and error. */
const props = defineProps<{
    label?: string;
    for?: string;
    hint?: string;
    error?: string | null;
    optional?: boolean;
    class?: string;
}>();
</script>

<template>
    <div :class="cn('flex flex-col gap-1.5', props.class)">
        <div v-if="label || $slots.aside" class="flex items-center justify-between gap-2">
            <label v-if="label" :for="props.for" class="text-xs font-medium text-muted-foreground">
                {{ label }}
                <span v-if="optional" class="font-normal text-subtle-foreground">(optional)</span>
            </label>
            <slot name="aside" />
        </div>
        <slot />
        <p v-if="error" class="text-xs text-destructive" role="alert">{{ error }}</p>
        <p v-else-if="hint" class="text-xs text-muted-foreground">{{ hint }}</p>
    </div>
</template>
