<script setup lang="ts">
import { Head } from '@inertiajs/vue3';
import { Check } from '@lucide/vue';
import AppLogo from '@/components/AppLogo.vue';
import CodeBlock from '@/components/CodeBlock.vue';
import ThemeToggle from '@/components/ThemeToggle.vue';
import { useStatusToast } from '@/composables/useFlash';

defineProps<{ title: string; description?: string }>();

useStatusToast();

const sample = `const { data } = await tp
  .from('documents')
  .nearest('embedding', queryVector, { k: 5 })`;
</script>

<template>
    <Head :title="title" />
    <div class="grid min-h-dvh bg-background lg:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)]">
        <div class="flex flex-col px-6 py-6 sm:px-10">
            <div class="flex items-center justify-between">
                <Link href="/" aria-label="Tidepool home"><AppLogo /></Link>
                <ThemeToggle />
            </div>
            <div class="mx-auto flex w-full max-w-sm flex-1 flex-col justify-center gap-8 py-12">
                <div class="flex flex-col gap-2">
                    <h1 class="text-2xl font-semibold tracking-tight">{{ title }}</h1>
                    <p v-if="description" class="text-sm text-muted-foreground">{{ description }}</p>
                </div>
                <slot />
            </div>
            <p class="text-center text-xs text-subtle-foreground">
                Self-hosted Tidepool. Your data stays in files you own.
            </p>
        </div>
        <aside class="relative hidden overflow-hidden border-l bg-surface lg:flex lg:flex-col lg:justify-center">
            <div class="absolute inset-0 bg-grid [mask-image:radial-gradient(ellipse_at_center,black_20%,transparent_75%)]" />
            <div class="relative mx-auto flex max-w-md flex-col gap-8 px-10">
                <div class="flex flex-col gap-3">
                    <span class="label-xs">Tidepool</span>
                    <p class="text-2xl leading-snug font-medium tracking-tight text-foreground">
                        A backend your agents can drive. <span class="text-muted-foreground">Turso databases, Go functions
                        and an MCP server, in one binary.</span>
                    </p>
                </div>
                <ul class="flex flex-col gap-2 text-sm text-muted-foreground">
                    <li v-for="item in ['REST, realtime and storage for every table', 'Vector search with F32_BLOB columns', 'Business rules as Go hooks, not policies']" :key="item" class="flex items-center gap-2">
                        <Check class="size-4 text-brand-text" /> {{ item }}
                    </li>
                </ul>
                <CodeBlock :code="sample" language="typescript" title="search.ts" />
            </div>
        </aside>
    </div>
</template>
