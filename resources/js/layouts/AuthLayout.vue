<script setup lang="ts">
import { Head } from '@inertiajs/vue3';
import AppLogo from '@/components/AppLogo.vue';
import DepthContours from '@/components/marketing/DepthContours.vue';
import ThemeToggle from '@/components/ThemeToggle.vue';
import { useStatusToast } from '@/composables/useFlash';

defineProps<{ title: string; description?: string }>();

useStatusToast();
</script>

<template>
    <Head :title="title" />
    <div class="grid min-h-dvh bg-background lg:grid-cols-2">
        <div class="flex flex-col px-5 sm:px-8 lg:px-12">
            <div class="flex h-14 items-center justify-between">
                <Link href="/" aria-label="Tidepool home" class="flex"><AppLogo /></Link>
                <ThemeToggle />
            </div>
            <main class="mx-auto flex w-full max-w-md flex-1 flex-col justify-center gap-10 py-12">
                <div>
                    <h1 class="text-5xl leading-none font-semibold tracking-[-0.04em] text-balance sm:text-6xl">
                        {{ title }}
                    </h1>
                    <p v-if="description" class="mt-5 text-lg leading-7 text-muted-foreground">{{ description }}</p>
                </div>
                <slot />
            </main>
        </div>
        <aside
            class="deep dark sticky top-0 hidden h-dvh items-end overflow-hidden bg-background text-foreground lg:flex"
        >
            <div class="absolute -top-[10%] -right-[15%] w-full">
                <DepthContours>
                    <p class="font-medium">&lt;ref&gt;.db</p>
                </DepthContours>
            </div>
            <div class="absolute inset-x-0 bottom-0 h-1/2 bg-linear-to-t from-background" />
            <p class="relative max-w-2xl p-12 text-4xl font-semibold tracking-tight text-balance xl:text-5xl">
                Your data stays in files you own
            </p>
        </aside>
    </div>
</template>
