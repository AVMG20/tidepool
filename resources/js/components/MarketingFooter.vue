<script setup lang="ts">
import AppLogo from '@/components/AppLogo.vue';
import { cn } from '@/lib/utils';

defineProps<{ wide?: boolean }>();

interface FooterLink {
    href: string;
    label: string;
    /** Plain file served by the backend, not an Inertia page. */
    raw?: boolean;
}

const columns: { title: string; links: FooterLink[] }[] = [
    {
        title: 'Product',
        links: [
            { href: '/docs/rest', label: 'Data APIs' },
            { href: '/docs/auth', label: 'Authentication' },
            { href: '/docs/storage', label: 'Storage & images' },
            { href: '/docs/realtime', label: 'Realtime' },
            { href: '/docs/functions', label: 'Go functions & hooks' },
            { href: '/docs/webhooks', label: 'Webhooks' },
        ],
    },
    {
        title: 'Developers',
        links: [
            { href: '/docs', label: 'Getting started' },
            { href: '/docs/js-client', label: 'JS client reference' },
            { href: '/docs/mcp', label: 'MCP & agents' },
            { href: '/docs/tokens', label: 'Tokens & scopes' },
            { href: '/sdk/tidepool.js', label: 'tidepool.js', raw: true },
            { href: '/sdk/tidepool.d.ts', label: 'tidepool.d.ts', raw: true },
        ],
    },
    {
        title: 'Resources',
        links: [
            { href: '/docs/self-hosting', label: 'Self-hosting' },
            { href: '/projects', label: 'Dashboard' },
            { href: '/login', label: 'Sign in' },
            { href: '/register', label: 'Create an account' },
        ],
    },
];
</script>

<template>
    <footer class="deep dark border-t bg-background text-foreground">
        <div :class="cn('shell grid gap-10 py-16 md:grid-cols-[1.6fr_1fr_1fr_1fr] lg:py-20', wide && 'max-w-none')">
            <div class="flex flex-col gap-4">
                <AppLogo />
                <p class="max-w-xs text-sm leading-6 text-muted-foreground">
                    A self-hosted backend on Turso, for apps and the agents that build them.
                </p>
            </div>
            <nav v-for="col in columns" :key="col.title" :aria-label="col.title" class="text-sm">
                <p class="font-medium">{{ col.title }}</p>
                <ul class="mt-4 flex flex-col gap-2.5">
                    <li v-for="l in col.links" :key="l.href">
                        <component
                            :is="l.raw ? 'a' : 'Link'"
                            :href="l.href"
                            class="text-muted-foreground transition-colors hover:text-foreground"
                            >{{ l.label }}</component
                        >
                    </li>
                </ul>
            </nav>
        </div>
    </footer>
</template>
