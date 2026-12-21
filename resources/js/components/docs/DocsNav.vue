<script setup lang="ts">
import { cn } from '@/lib/utils';
import { docHref, type DocGroup } from './docs';

defineProps<{ groups: DocGroup[]; current: string }>();
defineEmits<{ navigate: [] }>();
</script>

<template>
    <nav aria-label="Documentation" class="flex flex-col gap-7">
        <div v-for="group in groups" :key="group.label" class="flex flex-col gap-2">
            <h2 class="flex items-center gap-2 text-[13px] font-semibold text-foreground">
                <span class="flex size-6 items-center justify-center rounded-md border bg-surface-2 text-brand-text">
                    <component :is="group.icon" class="size-3.5" />
                </span>
                {{ group.label }}
            </h2>
            <ul class="ml-3 flex flex-col border-l">
                <li v-for="item in group.items" :key="item.slug">
                    <Link
                        :href="docHref(item.slug)"
                        :aria-current="item.slug === current ? 'page' : undefined"
                        :class="
                            cn(
                                '-ml-px block border-l border-transparent py-1.5 pl-4 text-sm text-muted-foreground transition-colors hover:border-border-strong hover:text-foreground',
                                item.slug === current && 'border-brand font-medium text-foreground hover:border-brand',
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
