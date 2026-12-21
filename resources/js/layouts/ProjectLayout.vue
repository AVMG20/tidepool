<script setup lang="ts">
import { Head, usePage } from '@inertiajs/vue3';
import { BookOpen, Menu } from '@lucide/vue';
import { computed, ref } from 'vue';
import AppLogo from '@/components/AppLogo.vue';
import ConnectDialog from '@/components/ConnectDialog.vue';
import ProjectSwitcher from '@/components/ProjectSwitcher.vue';
import ThemeToggle from '@/components/ThemeToggle.vue';
import UserMenu from '@/components/UserMenu.vue';
import { Button } from '@/components/ui/button';
import { Sheet, SheetContent, SheetTitle } from '@/components/ui/sheet';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { useStatusToast } from '@/composables/useFlash';
import { activeNavKey, allProjectNav, projectNav } from '@/lib/nav';
import { cn } from '@/lib/utils';
import type { ProjectProps } from '@/types';

const props = withDefaults(
    defineProps<{
        /** Page title (tab title and breadcrumb). */
        title: string;
        /** Heading for the section sidebar (shown when the `sidebar` slot is used). */
        sidebarTitle?: string;
        /** Remove the content padding (editors that fill the screen). */
        flush?: boolean;
        /** Content max width when not flush. */
        width?: 'default' | 'wide' | 'full';
    }>(),
    { width: 'default' },
);

const page = usePage<ProjectProps>();
const project = computed(() => page.props.project);
const projects = computed(() => page.props.projects ?? []);
const active = computed(() => activeNavKey(page.url, project.value.ref));
const href = (path: string) => `/project/${project.value.ref}${path}`;
const mobileOpen = ref(false);

useStatusToast();
</script>

<template>
    <Head :title="`${title} · ${project.name}`" />
    <div class="flex h-dvh overflow-hidden bg-background text-sm">
        <!-- Icon rail -->
        <nav
            aria-label="Project"
            class="hidden w-14 shrink-0 flex-col items-center gap-1 border-r bg-sidebar pb-2 md:flex"
        >
            <div class="mb-1 flex h-12 w-full shrink-0 items-center justify-center border-b">
                <Link href="/projects" class="flex size-9 items-center justify-center rounded-md hover:bg-sidebar-accent" aria-label="All projects">
                    <AppLogo :wordmark="false" />
                </Link>
            </div>
            <template v-for="(group, g) in projectNav" :key="g">
                <div v-if="g > 0" class="my-1 h-px w-6 bg-border" />
                <Tooltip v-for="item in group" :key="item.key" :delay-duration="0">
                    <TooltipTrigger as-child>
                        <Link
                            :href="href(item.path)"
                            :aria-label="item.label"
                            :aria-current="active === item.key ? 'page' : undefined"
                            :class="
                                cn(
                                    'flex size-9 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-sidebar-accent hover:text-foreground',
                                    active === item.key && 'bg-sidebar-accent text-foreground ring-1 ring-border-strong',
                                )
                            "
                        >
                            <component :is="item.icon" class="size-[18px]" :stroke-width="1.6" />
                        </Link>
                    </TooltipTrigger>
                    <TooltipContent side="right">{{ item.label }}</TooltipContent>
                </Tooltip>
            </template>
        </nav>

        <div class="flex min-w-0 flex-1 flex-col">
            <!-- Top bar -->
            <header class="flex h-12 shrink-0 items-center gap-2 border-b bg-sidebar px-3">
                <Button variant="ghost" size="icon-sm" class="md:hidden" aria-label="Open navigation" @click="mobileOpen = true">
                    <Menu />
                </Button>
                <nav aria-label="Breadcrumb" class="flex min-w-0 items-center gap-1 text-muted-foreground">
                    <Link href="/projects" class="hidden truncate px-1 hover:text-foreground sm:inline">Projects</Link>
                    <span class="hidden text-subtle-foreground sm:inline" aria-hidden="true">/</span>
                    <ProjectSwitcher :project="project" :projects="projects" />
                    <span class="hidden text-subtle-foreground sm:inline" aria-hidden="true">/</span>
                    <span class="hidden truncate px-1 text-foreground sm:inline">{{ title }}</span>
                </nav>
                <div class="ml-auto flex shrink-0 items-center gap-1">
                    <slot name="actions" />
                    <ConnectDialog :project="project" />
                    <Button variant="ghost" size="icon-sm" as-child class="hidden sm:inline-flex">
                        <Link href="/docs" aria-label="Documentation"><BookOpen /></Link>
                    </Button>
                    <div class="hidden sm:flex"><ThemeToggle /></div>
                    <UserMenu />
                </div>
            </header>

            <div class="flex min-h-0 flex-1">
                <!-- Section sidebar -->
                <aside
                    v-if="$slots.sidebar"
                    class="hidden w-60 shrink-0 flex-col border-r bg-sidebar lg:flex"
                    :aria-label="sidebarTitle ?? title"
                >
                    <div v-if="sidebarTitle" class="flex h-11 shrink-0 items-center border-b px-4">
                        <h2 class="text-sm font-medium text-foreground">{{ sidebarTitle }}</h2>
                    </div>
                    <div class="flex min-h-0 flex-1 flex-col"><slot name="sidebar" /></div>
                </aside>

                <main :class="cn('min-w-0 flex-1', flush ? 'flex flex-col overflow-hidden' : 'overflow-y-auto')">
                    <slot v-if="flush" />
                    <div
                        v-else
                        :class="
                            cn(
                                'mx-auto flex w-full flex-col gap-6 px-4 py-6 sm:px-6 lg:px-8 lg:py-8',
                                props.width === 'default' && 'max-w-6xl',
                                props.width === 'wide' && 'max-w-[1400px]',
                            )
                        "
                    >
                        <slot />
                    </div>
                </main>
            </div>
        </div>

        <!-- Mobile navigation -->
        <Sheet v-model:open="mobileOpen">
            <SheetContent side="left" class="w-72 gap-0 p-0">
                <SheetTitle class="flex h-12 items-center border-b px-4"><AppLogo /></SheetTitle>
                <nav aria-label="Project" class="flex flex-col gap-0.5 overflow-y-auto p-2">
                    <Link
                        v-for="item in allProjectNav"
                        :key="item.key"
                        :href="href(item.path)"
                        :class="
                            cn(
                                'flex items-center gap-3 rounded-md px-3 py-2 text-muted-foreground hover:bg-accent hover:text-foreground',
                                active === item.key && 'bg-accent text-foreground',
                            )
                        "
                        @click="mobileOpen = false"
                    >
                        <component :is="item.icon" class="size-4" />
                        {{ item.label }}
                    </Link>
                </nav>
                <div v-if="$slots.sidebar" class="flex min-h-0 flex-1 flex-col border-t">
                    <slot name="sidebar" />
                </div>
            </SheetContent>
        </Sheet>
    </div>
</template>
