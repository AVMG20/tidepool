<script setup lang="ts">
/** The "On this page" list for narrow screens, where there's no room for the right-hand column. */
import { ChevronDown, ListTree } from '@lucide/vue';
import { ref, watch } from 'vue';
import type { TocEntry } from '@/lib/markdown';
import { cn } from '@/lib/utils';

const props = defineProps<{ items: TocEntry[] }>();
const emit = defineEmits<{ select: [id: string] }>();

const open = ref(false);
watch(
    () => props.items,
    () => (open.value = false),
);

function select(id: string) {
    open.value = false;
    emit('select', id);
}
</script>

<template>
    <div class="rounded-lg border bg-card/60">
        <button
            type="button"
            class="flex w-full items-center gap-2 px-4 py-3 text-sm font-medium text-foreground"
            :aria-expanded="open"
            @click="open = !open"
        >
            <ListTree class="size-4 text-muted-foreground" />
            On this page
            <ChevronDown
                :class="cn('ml-auto size-4 text-muted-foreground transition-transform', open && 'rotate-180')"
            />
        </button>
        <ul v-if="open" class="flex flex-col border-t px-4 py-3 text-sm">
            <li v-for="entry in items" :key="entry.id">
                <a
                    :href="`#${entry.id}`"
                    :class="cn('block py-1 text-muted-foreground hover:text-foreground', entry.depth === 3 && 'pl-4')"
                    @click.prevent="select(entry.id)"
                    >{{ entry.text }}</a
                >
            </li>
        </ul>
    </div>
</template>
