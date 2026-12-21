<script setup lang="ts">
import { usePage } from '@inertiajs/vue3';
import { Menu, Search } from '@lucide/vue';
import { computed, defineAsyncComponent, onBeforeUnmount, onMounted, ref } from 'vue';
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
import { cn } from '@/lib/utils';
import type { SharedProps } from '@/types';

/** `wide` drops the page cap, for the full-width docs. */
defineProps<{ wide?: boolean }>();

const page = usePage<SharedProps>();
const user = computed(() => page.props.auth?.user ?? null);
const path = computed(() => page.url.split('?')[0]);

const links = [
    { href: '/docs', label: 'Docs' },
    { href: '/docs/js-client', label: 'JS client' },
    { href: '/docs/rest', label: 'REST' },
    { href: '/docs/functions', label: 'Functions' },
    { href: '/docs/mcp', label: 'MCP' },
    { href: '/docs/self-hosting', label: 'Self-hosting' },
];

const DocsSearch = defineAsyncComponent(() => import('@/components/docs/DocsSearch.vue'));
const searching = ref(false);
/** Set on the first search, so its code and the docs load only when needed. */
const searched = ref(false);
function search() {
    searched.value = true;
    searching.value = true;
}
function onKeydown(e: KeyboardEvent) {
    const typing = (e.target as HTMLElement).closest('input, textarea, select, [contenteditable]');
    if (((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') || (e.key === '/' && !typing)) {
        e.preventDefault();
        search();
    }
}

const scrolled = ref(false);
const onScroll = () => (scrolled.value = window.scrollY > 8);
onMounted(() => {
    onScroll();
    window.addEventListener('scroll', onScroll, { passive: true });
    window.addEventListener('keydown', onKeydown);
});
onBeforeUnmount(() => {
    window.removeEventListener('scroll', onScroll);
    window.removeEventListener('keydown', onKeydown);
});
</script>

<template>
    <header
        :class="
            cn(
                'sticky top-0 z-40 border-b border-transparent transition-[background-color,border-color] duration-200',
                scrolled && 'border-border/60 bg-background/95 backdrop-blur-md',
            )
        "
    >
        <div :class="cn('shell flex h-14 items-center gap-3 lg:gap-8', wide && 'max-w-none')">
            <Link href="/" aria-label="Tidepool home" class="flex shrink-0"><AppLogo /></Link>
            <nav aria-label="Main" class="hidden items-center gap-6 text-sm lg:flex">
                <Link
                    v-for="l in links"
                    :key="l.href"
                    :href="l.href"
                    :aria-current="path === l.href ? 'page' : undefined"
                    :class="cn('text-muted-foreground transition-colors hover:text-foreground', path === l.href && 'text-foreground')"
                    >{{ l.label }}</Link
                >
            </nav>
            <div class="ml-auto flex items-center gap-1.5">
                <button
                    type="button"
                    aria-label="Search the docs"
                    class="flex size-7 cursor-pointer items-center justify-center gap-2 rounded-md text-sm text-muted-foreground transition-colors outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50 xl:mr-2 xl:h-8 xl:w-56 xl:justify-start xl:border xl:bg-background/60 xl:px-3 xl:hover:border-border-strong"
                    @click="search"
                >
                    <Search class="size-3.5" />
                    <span class="hidden xl:inline">Search the docs</span>
                    <kbd class="ml-auto hidden text-xs xl:inline">/</kbd>
                </button>
                <Button variant="ghost" size="icon-sm" as-child class="hidden sm:inline-flex">
                    <a href="https://github.com/AVMG20/tidepool" target="_blank" rel="noreferrer" aria-label="Tidepool on GitHub">
                        <svg viewBox="0 0 16 16" class="size-4" fill="currentColor" aria-hidden="true">
                            <path
                                d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0016 8c0-4.42-3.58-8-8-8z"
                            />
                        </svg>
                    </a>
                </Button>
                <ThemeToggle />
                <template v-if="user">
                    <Button size="sm" as-child><Link href="/projects">Dashboard</Link></Button>
                </template>
                <template v-else>
                    <Button variant="ghost" size="sm" as-child class="hidden sm:inline-flex"><Link href="/login">Sign in</Link></Button>
                    <Button size="sm" as-child><Link href="/register">Start your project</Link></Button>
                </template>
                <slot name="menu">
                    <DropdownMenu>
                        <DropdownMenuTrigger as-child>
                            <Button variant="ghost" size="icon-sm" class="lg:hidden" aria-label="Open menu"><Menu /></Button>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent align="end" class="w-52">
                            <DropdownMenuItem v-for="l in links" :key="l.href" as-child>
                                <Link :href="l.href">{{ l.label }}</Link>
                            </DropdownMenuItem>
                            <DropdownMenuSeparator />
                            <DropdownMenuItem as-child>
                                <a href="https://github.com/AVMG20/tidepool" target="_blank" rel="noreferrer">GitHub</a>
                            </DropdownMenuItem>
                            <DropdownMenuItem v-if="!user" as-child><Link href="/login">Sign in</Link></DropdownMenuItem>
                        </DropdownMenuContent>
                    </DropdownMenu>
                </slot>
            </div>
        </div>
        <DocsSearch v-if="searched" v-model:open="searching" />
    </header>
</template>
