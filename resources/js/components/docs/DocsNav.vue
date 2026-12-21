<script setup lang="ts">
import { cn } from '@/lib/utils';
import { docHref, type DocGroup } from './docs';

defineProps<{ groups: DocGroup[]; current: string }>();
defineEmits<{ navigate: [] }>();
</script>

<template>
    <nav aria-label="Documentation" class="flex flex-col gap-8 text-sm">
        <div v-for="group in groups" :key="group.label">
            <h2 class="font-semibold">{{ group.label }}</h2>
            <ul class="mt-2">
                <li v-for="item in group.items" :key="item.slug">
                    <Link
                        :href="docHref(item.slug)"
                        :aria-current="item.slug === current ? 'page' : undefined"
                        :class="
                            cn(
                                'relative block py-1.5 text-muted-foreground transition-colors hover:text-foreground',
                                item.slug === current &&
                                    'font-medium text-foreground before:absolute before:top-1/2 before:-left-4 before:size-1.5 before:-translate-y-1/2 before:rounded-full before:bg-brand',
                            )
                        "
                        @click="$emit('navigate')"
                    >
                        {{ item.title }}
                    </Link>
                </li>
            </ul>
        </div>
    </nav>
</template>
