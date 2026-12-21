<script setup lang="ts">
import { router, usePage } from '@inertiajs/vue3';
import { BookOpen, FolderKanban, KeyRound, LogIn, LogOut, Moon, Shield, Sun } from '@lucide/vue';
import { computed } from 'vue';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuLabel,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { useTheme } from '@/composables/useTheme';
import type { SharedProps } from '@/types';

const page = usePage<SharedProps>();
const user = computed(() => page.props.auth?.user ?? null);
const initials = computed(() =>
    (user.value?.name || user.value?.email || '?')
        .split(/[\s@.]+/)
        .filter(Boolean)
        .slice(0, 2)
        .map((s) => s[0]!.toUpperCase())
        .join(''),
);
const { theme, toggle } = useTheme();
</script>

<template>
    <DropdownMenu v-if="user">
        <DropdownMenuTrigger
            class="flex size-7 items-center justify-center rounded-full border bg-surface-2 text-[11px] font-semibold text-muted-foreground outline-none hover:border-border-strong hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50"
            aria-label="Account menu"
        >
            {{ initials }}
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" class="w-60">
            <DropdownMenuLabel class="flex flex-col gap-0.5 font-normal">
                <span class="truncate text-sm font-medium text-foreground">{{ user.name }}</span>
                <span class="truncate text-xs text-muted-foreground">{{ user.email }}</span>
            </DropdownMenuLabel>
            <DropdownMenuSeparator />
            <DropdownMenuItem as-child>
                <Link href="/projects"><FolderKanban /> All projects</Link>
            </DropdownMenuItem>
            <DropdownMenuItem as-child>
                <Link href="/account/tokens"><KeyRound /> Account tokens</Link>
            </DropdownMenuItem>
            <DropdownMenuItem as-child>
                <Link href="/account/oauth"><LogIn /> OAuth connections</Link>
            </DropdownMenuItem>
            <DropdownMenuItem v-if="user.is_admin" as-child>
                <Link href="/admin"><Shield /> Admin</Link>
            </DropdownMenuItem>
            <DropdownMenuItem as-child>
                <Link href="/docs"><BookOpen /> Documentation</Link>
            </DropdownMenuItem>
            <DropdownMenuItem @select.prevent="toggle">
                <component :is="theme === 'dark' ? Sun : Moon" />
                {{ theme === 'dark' ? 'Light theme' : 'Dark theme' }}
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem @select="router.post('/logout')"><LogOut /> Log out</DropdownMenuItem>
        </DropdownMenuContent>
    </DropdownMenu>
</template>
