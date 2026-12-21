<script setup lang="ts">
import { router } from '@inertiajs/vue3';
import { Check, ChevronsUpDown, Plus } from '@lucide/vue';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuLabel,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import type { Project, ProjectSummary } from '@/types';

defineProps<{ project: Project; projects: ProjectSummary[] }>();
</script>

<template>
    <DropdownMenu>
        <DropdownMenuTrigger
            class="flex h-7 max-w-[7.5rem] items-center gap-1.5 sm:max-w-[14rem] rounded-md px-2 text-sm font-medium text-foreground outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring/50"
        >
            <span class="truncate">{{ project.name }}</span>
            <ChevronsUpDown class="size-3.5 shrink-0 text-muted-foreground" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" class="w-64">
            <DropdownMenuLabel class="label-xs">Projects</DropdownMenuLabel>
            <div class="max-h-72 overflow-y-auto">
                <DropdownMenuItem
                    v-for="p in projects"
                    :key="p.ref"
                    @select="p.ref !== project.ref && router.visit(`/project/${p.ref}`)"
                >
                    <span class="flex min-w-0 flex-1 flex-col">
                        <span class="truncate">{{ p.name }}</span>
                        <span class="truncate font-mono text-[10px] text-muted-foreground">{{ p.ref }}</span>
                    </span>
                    <Check v-if="p.ref === project.ref" class="text-brand-text" />
                </DropdownMenuItem>
            </div>
            <DropdownMenuSeparator />
            <DropdownMenuItem as-child>
                <Link href="/projects?new=1"><Plus /> New project</Link>
            </DropdownMenuItem>
            <DropdownMenuItem as-child>
                <Link href="/projects">All projects</Link>
            </DropdownMenuItem>
        </DropdownMenuContent>
    </DropdownMenu>
</template>
