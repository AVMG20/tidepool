<script setup lang="ts">
import { computed } from 'vue';
import { cn } from '@/lib/utils';

/** A thin meter: green under 80%, amber from 80%, red when over the limit. */
const props = defineProps<{ value: number; max: number; label?: string; class?: string }>();

const ratio = computed(() => (props.max > 0 ? props.value / props.max : props.value > 0 ? 1 : 0));
const tone = computed(() => (ratio.value >= 1 ? 'bg-destructive' : ratio.value >= 0.8 ? 'bg-warning' : 'bg-brand'));
</script>

<template>
    <div
        role="meter"
        :aria-label="label"
        :aria-valuenow="value"
        aria-valuemin="0"
        :aria-valuemax="max"
        :class="cn('h-1.5 w-full overflow-hidden rounded-full bg-secondary', props.class)"
    >
        <div :class="cn('h-full rounded-full transition-[width]', tone)" :style="{ width: `${Math.min(100, ratio * 100)}%` }" />
    </div>
</template>
