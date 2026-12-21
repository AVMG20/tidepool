<script setup lang="ts">
import { cn } from '@/lib/utils';

const props = withDefaults(defineProps<{ class?: string; wordmark?: boolean }>(), { wordmark: true });
</script>

<template>
    <span :class="cn('inline-flex items-center gap-2 text-foreground', props.class)">
        <svg viewBox="0 0 32 32" class="size-6 shrink-0" aria-hidden="true">
            <rect width="32" height="32" rx="8" class="fill-surface-2 stroke-border" stroke-width="1" />
            <path
                d="M6 13c3.2 0 3.2-3 6.4-3s3.2 3 6.4 3 3.2-3 6.4-3"
                fill="none"
                stroke="var(--brand)"
                stroke-opacity=".45"
                stroke-width="2.4"
                stroke-linecap="round"
            />
            <path
                d="M6 19.5c3.2 0 3.2-3 6.4-3s3.2 3 6.4 3 3.2-3 6.4-3"
                fill="none"
                stroke="var(--brand)"
                stroke-width="2.4"
                stroke-linecap="round"
            />
        </svg>
        <span v-if="wordmark" class="text-[15px] font-semibold tracking-tight">Tidepool</span>
    </span>
</template>
