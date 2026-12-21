<script setup lang="ts">
import { AlertTriangle, Code2, Loader2, MoreHorizontal, Plus, Unlink } from '@lucide/vue';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Switch } from '@/components/ui/switch';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { cn } from '@/lib/utils';
import type { HookEvent } from '@/types';
import { eventLabel, eventSummary } from './templates';
import { useHooks, type Attachment } from './useHooks';

/** One event's card in the hooks panel: its attached functions, or a hint when there are none. */
defineProps<{
    event: HookEvent;
    title: string;
    attachments: Attachment[];
    isView?: boolean;
    /** The busy key of the panel ("<fn id>:..."), to show a spinner and lock the switches. */
    busy: string | null;
}>();
const emit = defineEmits<{
    add: [event: HookEvent];
    toggle: [a: Attachment, enabled: boolean];
    remove: [a: Attachment];
}>();

const hooks = useHooks();
</script>

<template>
    <div role="group" class="flex flex-col rounded-lg border bg-card" :aria-label="eventLabel(event)">
        <div class="flex items-center gap-2 border-b px-3 py-1.5">
            <span class="text-[13px] font-medium">{{ title }}</span>
            <span class="truncate font-mono text-[10px] text-subtle-foreground">{{ event }}</span>
            <span
                v-if="attachments.length"
                class="rounded-full bg-brand/10 px-1.5 text-[10px] font-medium text-brand-text tabular-nums"
                >{{ attachments.length }}</span
            >
            <Button
                variant="ghost"
                size="xs"
                class="ml-auto"
                :disabled="isView"
                :aria-label="`Add a ${event} hook`"
                @click="emit('add', event)"
            >
                <Plus /> Add
            </Button>
        </div>

        <div v-if="!hooks.loaded.value" class="flex items-center gap-2 px-3 py-2.5 text-xs text-muted-foreground">
            <Loader2 class="size-3.5 animate-spin" /> Loading…
        </div>
        <p v-else-if="!attachments.length" class="px-3 py-2.5 text-xs leading-5 text-subtle-foreground">
            {{ eventSummary(event) }}
        </p>
        <ul v-else class="divide-y">
            <li
                v-for="a in attachments"
                :key="`${a.fn.id}-${a.table}`"
                :class="cn('flex items-center gap-2 px-3 py-2', !a.fn.enabled && 'opacity-60')"
            >
                <Code2 class="size-3.5 shrink-0 text-muted-foreground" />
                <Link
                    :href="hooks.editUrl(a.fn.slug)"
                    class="min-w-0 truncate font-mono text-xs text-foreground hover:text-brand-text hover:underline"
                    >{{ a.fn.slug }}</Link
                >
                <Badge v-if="a.table === '*'" variant="outline" title="Attached to every table">all tables</Badge>
                <Tooltip v-if="a.fn.build_error">
                    <TooltipTrigger as-child>
                        <AlertTriangle class="size-3.5 shrink-0 text-destructive" aria-label="Build error" />
                    </TooltipTrigger>
                    <TooltipContent class="max-w-sm font-mono">{{ a.fn.build_error }}</TooltipContent>
                </Tooltip>
                <span class="ml-auto flex shrink-0 items-center gap-1.5">
                    <Loader2 v-if="busy?.startsWith(`${a.fn.id}:`)" class="size-3.5 animate-spin text-muted-foreground" />
                    <Switch
                        :model-value="a.fn.enabled"
                        :aria-label="`${a.fn.enabled ? 'Disable' : 'Enable'} ${a.fn.slug}`"
                        :disabled="!!busy"
                        @update:model-value="emit('toggle', a, $event)"
                    />
                    <DropdownMenu>
                        <DropdownMenuTrigger as-child>
                            <Button variant="ghost" size="icon-xs" :aria-label="`${a.fn.slug} options`"><MoreHorizontal /></Button>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent align="end" class="w-52">
                            <DropdownMenuItem as-child>
                                <Link :href="hooks.editUrl(a.fn.slug)"><Code2 /> Open in editor</Link>
                            </DropdownMenuItem>
                            <DropdownMenuSeparator />
                            <DropdownMenuItem class="text-destructive focus:text-destructive" @select="emit('remove', a)">
                                <Unlink />
                                {{ a.table === '*' ? 'Remove from all tables' : 'Remove from this table' }}
                            </DropdownMenuItem>
                        </DropdownMenuContent>
                    </DropdownMenu>
                </span>
            </li>
        </ul>
    </div>
</template>
