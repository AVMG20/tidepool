<script setup lang="ts">
import { cn } from '@/lib/utils';

export interface KeyValueItem {
    label: string;
    value?: string | number | null;
    mono?: boolean;
}

const props = defineProps<{ items: KeyValueItem[]; class?: string }>();
</script>

<template>
    <dl :class="cn('divide-y rounded-lg border bg-card text-sm', props.class)">
        <div v-for="item in items" :key="item.label" class="grid grid-cols-[minmax(8rem,30%)_1fr] gap-4 px-4 py-2.5">
            <dt class="text-muted-foreground">{{ item.label }}</dt>
            <dd :class="cn('min-w-0 truncate text-foreground', item.mono && 'font-mono text-xs leading-5')">
                <slot :name="item.label" :item="item">{{ item.value ?? '—' }}</slot>
            </dd>
        </div>
    </dl>
</template>
