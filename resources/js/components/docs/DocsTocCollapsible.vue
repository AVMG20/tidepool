<script setup lang="ts">
/** The "On this page" list for narrow screens, where there's no room for the right-hand column. */
import { ChevronDown } from '@lucide/vue';
import { ref } from 'vue';
import type { TocEntry } from '@/lib/markdown';

defineProps<{ items: TocEntry[] }>();
const emit = defineEmits<{ select: [id: string] }>();

const details = ref<HTMLDetailsElement>();

function select(id: string) {
    details.value!.open = false;
    emit('select', id);
}
</script>

<template>
    <details ref="details" class="group border-y text-sm">
        <summary class="flex cursor-pointer list-none items-center justify-between py-3.5 font-medium [&::-webkit-details-marker]:hidden">
            On this page
            <ChevronDown class="size-4 text-muted-foreground transition-transform group-open:rotate-180" />
        </summary>
        <ul class="pb-4">
            <li v-for="entry in items" :key="entry.id" :class="entry.depth === 3 && 'pl-4'">
                <a
                    :href="`#${entry.id}`"
                    class="block py-1.5 text-muted-foreground hover:text-foreground"
                    @click.prevent="select(entry.id)"
                    >{{ entry.text }}</a
                >
            </li>
        </ul>
    </details>
</template>
