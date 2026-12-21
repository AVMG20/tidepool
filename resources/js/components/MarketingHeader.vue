<script setup lang="ts">
import { usePage } from '@inertiajs/vue3';
import { Menu } from '@lucide/vue';
import { computed } from 'vue';
import AppLogo from '@/components/AppLogo.vue';
import ThemeToggle from '@/components/ThemeToggle.vue';
import { Button } from '@/components/ui/button';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import type { SharedProps } from '@/types';

const page = usePage<SharedProps>();
const user = computed(() => page.props.auth?.user ?? null);
const path = computed(() => page.url.split('?')[0]);

const links = [
    { href: '/docs', label: 'Docs' },
    { href: '/docs/js-client', label: 'JS client' },
    { href: '/docs/rest', label: 'REST API' },
    { href: '/docs/functions', label: 'Functions' },
    { href: '/docs/mcp', label: 'MCP' },
    { href: '/docs/self-hosting', label: 'Self-hosting' },
];
</script>

<template>
    <header class="sticky top-0 z-40 border-b bg-background/80 backdrop-blur">
        <div class="mx-auto flex h-14 max-w-7xl items-center gap-6 px-4 sm:px-6 lg:gap-8">
            <Link href="/" aria-label="Tidepool home"><AppLogo /></Link>
            <nav aria-label="Main" class="hidden items-center gap-0.5 text-sm text-muted-foreground md:flex">
                <Link
                    v-for="l in links"
                    :key="l.href"
                    :href="l.href"
                    :aria-current="path === l.href ? 'page' : undefined"
                    class="rounded-md px-2.5 py-1 transition-colors hover:text-foreground"
                    :class="path === l.href && 'text-foreground'"
                    >{{ l.label }}</Link
                >
            </nav>
            <div class="ml-auto flex items-center gap-2">
                <ThemeToggle />
                <template v-if="user">
                    <Button size="sm" as-child><Link href="/projects">Dashboard</Link></Button>
                </template>
                <template v-else>
                    <Button variant="outline" size="sm" as-child><Link href="/login">Sign in</Link></Button>
                    <Button size="sm" as-child class="hidden sm:inline-flex">
                        <Link href="/register">Start your project</Link>
                    </Button>
                </template>
                <DropdownMenu>
                    <DropdownMenuTrigger as-child>
                        <Button variant="ghost" size="icon-sm" class="md:hidden" aria-label="Open menu"><Menu /></Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end" class="w-52">
                        <DropdownMenuItem v-for="l in links" :key="l.href" as-child>
                            <Link :href="l.href">{{ l.label }}</Link>
                        </DropdownMenuItem>
                        <template v-if="!user">
                            <DropdownMenuSeparator />
                            <DropdownMenuItem as-child><Link href="/register">Start your project</Link></DropdownMenuItem>
                        </template>
                    </DropdownMenuContent>
                </DropdownMenu>
            </div>
        </div>
    </header>
</template>
