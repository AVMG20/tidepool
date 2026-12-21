<script setup lang="ts">
import AppLogo from '@/components/AppLogo.vue';
import ThemeToggle from '@/components/ThemeToggle.vue';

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
    <footer class="border-t bg-surface">
        <div class="mx-auto grid max-w-7xl gap-10 px-4 py-14 sm:px-6 md:grid-cols-[1.6fr_1fr_1fr_1fr]">
            <div class="flex flex-col gap-4">
                <AppLogo />
                <p class="max-w-xs text-sm leading-6 text-muted-foreground">
                    A self-hosted backend on Turso, for apps and the agents that build them.
                </p>
            </div>
            <nav v-for="col in columns" :key="col.title" :aria-label="col.title" class="flex flex-col gap-3">
                <span class="label-xs">{{ col.title }}</span>
                <ul class="flex flex-col gap-2 text-sm">
                    <li v-for="l in col.links" :key="l.href">
                        <a v-if="l.raw" :href="l.href" class="font-mono text-[13px] text-muted-foreground hover:text-foreground">{{
                            l.label
                        }}</a>
                        <Link v-else :href="l.href" class="text-muted-foreground transition-colors hover:text-foreground">{{
                            l.label
                        }}</Link>
                    </li>
                </ul>
            </nav>
        </div>
        <div class="border-t">
            <div
                class="mx-auto flex max-w-7xl flex-wrap items-center justify-between gap-3 px-4 py-5 text-xs text-subtle-foreground sm:px-6"
            >
                <span>Tidepool · MIT licensed · Built with Turso, Go and Laravel for Go</span>
                <ThemeToggle />
            </div>
        </div>
    </footer>
</template>
