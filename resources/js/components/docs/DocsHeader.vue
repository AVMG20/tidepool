<script setup lang="ts">
import { usePage } from '@inertiajs/vue3';
import { Menu } from '@lucide/vue';
import { computed } from 'vue';
import AppLogo from '@/components/AppLogo.vue';
import ThemeToggle from '@/components/ThemeToggle.vue';
import { Button } from '@/components/ui/button';
import type { SharedProps } from '@/types';
import LlmInstructions from './LlmInstructions.vue';

defineProps<{ base: string; slug?: string | null }>();
defineEmits<{ menu: [] }>();

const page = usePage<SharedProps>();
const user = computed(() => page.props.auth?.user ?? null);
</script>

<template>
    <header class="sticky top-0 z-40 border-b bg-background/85 backdrop-blur-md">
        <div class="flex h-14 items-center gap-3 px-4 sm:px-6 lg:px-8">
            <Button
                variant="ghost"
                size="icon-sm"
                class="lg:hidden"
                aria-label="Open navigation"
                @click="$emit('menu')"
            >
                <Menu />
            </Button>
            <Link href="/" aria-label="Tidepool home" class="flex shrink-0 items-center"><AppLogo /></Link>
            <span class="h-5 w-px bg-border" aria-hidden="true" />
            <Link href="/docs" class="flex items-center text-[15px] leading-none font-medium text-muted-foreground hover:text-foreground">Docs</Link>

            <div class="ml-auto flex items-center gap-1.5">
                <LlmInstructions :base="base" :slug="slug" />
                <Button variant="ghost" size="icon-sm" as-child class="hidden sm:inline-flex">
                    <a
                        href="https://github.com/AVMG20/tidepool"
                        target="_blank"
                        rel="noreferrer"
                        aria-label="Tidepool on GitHub"
                    >
                        <svg viewBox="0 0 16 16" class="size-4" fill="currentColor" aria-hidden="true">
                            <path
                                d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0016 8c0-4.42-3.58-8-8-8z"
                            />
                        </svg>
                    </a>
                </Button>
                <ThemeToggle />
                <Button v-if="user" size="sm" as-child class="hidden sm:inline-flex"
                    ><Link href="/projects">Dashboard</Link></Button
                >
                <Button v-else size="sm" as-child class="hidden sm:inline-flex"
                    ><Link href="/register">Start your project</Link></Button
                >
            </div>
        </div>
    </header>
</template>
