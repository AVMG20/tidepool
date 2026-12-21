<script setup lang="ts">
/** The "On this page" list for the right-hand column, with the current section highlighted. */
import type { TocEntry } from '@/lib/markdown';
import { cn } from '@/lib/utils';

defineProps<{ items: TocEntry[]; activeId: string | null }>();
const emit = defineEmits<{ select: [id: string] }>();
</script>

<template>
    <p class="text-sm font-semibold">On this page</p>
    <ul class="mt-2 text-[13px] leading-5">
        <li v-for="entry in items" :key="entry.id">
            <a
                :href="`#${entry.id}`"
                :class="
                    cn(
                        'block py-1 text-muted-foreground transition-colors hover:text-foreground',
                        entry.depth === 3 && 'pl-4',
                        activeId === entry.id && 'text-brand-text hover:text-brand-text',
                    )
                "
                @click.prevent="emit('select', entry.id)"
                >{{ entry.text }}</a
            >
        </li>
    </ul>
</template>
