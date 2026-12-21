<script setup lang="ts">
/** The "On this page" list for the right-hand column, with the current section highlighted. */
import type { TocEntry } from '@/lib/markdown';
import { cn } from '@/lib/utils';

defineProps<{ items: TocEntry[]; activeId: string | null }>();
const emit = defineEmits<{ select: [id: string] }>();
</script>

<template>
    <span class="text-xs font-semibold text-foreground">On this page</span>
    <ul class="flex flex-col border-l text-[13px]">
        <li v-for="entry in items" :key="entry.id">
            <a
                :href="`#${entry.id}`"
                :class="
                    cn(
                        '-ml-px block border-l py-1 leading-5 text-muted-foreground transition-colors hover:text-foreground',
                        entry.depth === 3 ? 'pl-6' : 'pl-3',
                        activeId === entry.id ? 'border-brand text-foreground' : 'border-transparent',
                    )
                "
                @click.prevent="emit('select', entry.id)"
                >{{ entry.text }}</a
            >
        </li>
    </ul>
</template>
