<script setup lang="ts">
/** The compact table of contents at the top of each docs section, Laravel style. */
defineProps<{ items: { id: string; title: string }[] }>();
</script>

<template>
    <nav aria-label="On this page" class="rounded-lg border bg-surface px-5 py-4">
        <p class="mb-2 label-xs">On this page</p>
        <ul class="grid gap-x-8 gap-y-1.5 text-sm sm:grid-cols-2">
            <li v-for="item in items" :key="item.id" class="min-w-0">
                <a
                    :href="`#${item.id}`"
                    class="block truncate text-muted-foreground underline-offset-4 hover:text-brand-text hover:underline"
                    >{{ item.title }}</a
                >
            </li>
        </ul>
    </nav>
</template>
