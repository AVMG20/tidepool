<script setup lang="ts">
import { Head, usePage } from '@inertiajs/vue3';
import { computed } from 'vue';
import AppLogo from '@/components/AppLogo.vue';
import ThemeToggle from '@/components/ThemeToggle.vue';
import UserMenu from '@/components/UserMenu.vue';
import { useStatusToast } from '@/composables/useFlash';
import { cn } from '@/lib/utils';
import type { SharedProps } from '@/types';

defineProps<{ title: string }>();

const page = usePage<SharedProps>();
const path = computed(() => page.url.split('?')[0]);
const links = computed(() => [
    { href: '/projects', label: 'Projects' },
    { href: '/account/tokens', label: 'Account tokens' },
    { href: '/account/oauth', label: 'OAuth' },
    ...(page.props.auth?.user?.is_admin ? [{ href: '/admin', label: 'Admin' }] : []),
    { href: '/docs', label: 'Docs' },
]);

useStatusToast();
</script>

<template>
    <Head :title="title" />
    <div class="flex min-h-dvh flex-col bg-background">
        <header class="sticky top-0 z-30 border-b bg-sidebar/90 backdrop-blur">
            <div class="mx-auto flex h-12 max-w-6xl items-center gap-3 px-4 sm:gap-6 sm:px-6">
                <Link href="/projects" aria-label="Tidepool home" class="shrink-0"><AppLogo /></Link>
                <nav aria-label="Main" class="flex min-w-0 items-center gap-1 overflow-x-auto text-sm whitespace-nowrap [scrollbar-width:none]">
                    <Link
                        v-for="l in links"
                        :key="l.href"
                        :href="l.href"
                        :aria-current="path === l.href ? 'page' : undefined"
                        :class="
                            cn(
                                'rounded-md px-2.5 py-1 text-muted-foreground hover:text-foreground',
                                path === l.href && 'bg-accent text-foreground',
                            )
                        "
                        >{{ l.label }}</Link
                    >
                </nav>
                <div class="ml-auto flex shrink-0 items-center gap-1.5">
                    <ThemeToggle />
                    <UserMenu />
                </div>
            </div>
        </header>
        <main class="mx-auto flex w-full max-w-6xl flex-1 flex-col gap-6 px-4 py-8 sm:px-6">
            <slot />
        </main>
    </div>
</template>
