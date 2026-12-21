<script setup lang="ts">
import {
    AlertTriangle,
    ArrowRight,
    BookOpen,
    Code2,
    Loader2,
    MoreHorizontal,
    Plus,
    RefreshCw,
    Unlink,
    Zap,
} from '@lucide/vue';
import { computed, onMounted, ref } from 'vue';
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
import { confirm } from '@/composables/useConfirm';
import { cn } from '@/lib/utils';
import type { HookEvent } from '@/types';
import AddHookDialog from './AddHookDialog.vue';
import { HOOK_OPS, HOOK_PHASES, PHASE_INFO, eventFor, eventLabel, eventSummary, type HookOp } from './templates';
import { useHooks, type Attachment } from './useHooks';

const props = defineProps<{ table: string; isView?: boolean }>();

const hooks = useHooks();
const slots = computed(() => hooks.forTable(props.table));
const total = computed(() => hooks.countFor(props.table));

const addOpen = ref(false);
const addEvent = ref<HookEvent | null>(null);
const busy = ref<string | null>(null);

onMounted(() => void hooks.ensureLoaded());

function add(event: HookEvent | null) {
    addEvent.value = event;
    addOpen.value = true;
}

async function toggle(a: Attachment, enabled: boolean) {
    busy.value = `${a.fn.id}:enabled`;
    await hooks.setEnabled(a.fn, enabled);
    busy.value = null;
}

async function remove(a: Attachment) {
    const label = eventLabel(a.event).toLowerCase();
    const ok = await confirm({
        title: `Remove ${a.fn.slug} from ${label}?`,
        description:
            a.table === '*'
                ? `${a.fn.slug} is attached to every table. Removing it stops it for all tables, not just ${props.table}. The function itself is kept.`
                : `${a.fn.slug} stops running on ${label} of ${props.table}. The function itself is kept.`,
        confirmText: 'Remove hook',
        destructive: true,
    });
    if (!ok) return;
    busy.value = `${a.fn.id}:${a.event}`;
    await hooks.detach(a.fn, a.table, a.event);
    busy.value = null;
}

/** The marker drawn before the 2nd and 3rd phase columns. */
const lifecycle = [
    { label: 'before', marker: false },
    { label: 'write', marker: true },
    { label: 'after', marker: false },
    { label: 'commit', marker: true },
    { label: 'on', marker: false },
];
const opLabel: Record<HookOp, string> = { insert: 'Insert', update: 'Update', delete: 'Delete' };
</script>

<template>
    <div class="flex min-h-0 flex-1 flex-col overflow-y-auto">
        <div class="mx-auto flex w-full max-w-7xl flex-col gap-5 px-4 py-5 sm:px-6">
            <header class="flex flex-wrap items-start justify-between gap-3">
                <div class="min-w-0">
                    <h2 class="flex items-center gap-2 text-base font-semibold tracking-tight">
                        <Zap class="size-4 text-brand-text" /> Hooks on <span class="font-mono">{{ table }}</span>
                    </h2>
                    <p class="mt-1 max-w-3xl text-sm text-muted-foreground">
                        Go functions that run on every write to this table, whether it comes from REST, MCP, the dashboard
                        or another function. Each write passes through three phases; raw SQL skips them.
                    </p>
                </div>
                <div class="flex items-center gap-1.5">
                    <Button variant="ghost" size="sm" as-child>
                        <Link href="/docs/hooks"><BookOpen /> Docs</Link>
                    </Button>
                    <Tooltip>
                        <TooltipTrigger as-child>
                            <Button
                                variant="ghost"
                                size="icon-sm"
                                aria-label="Refresh hooks"
                                :disabled="hooks.loading.value"
                                @click="hooks.refresh()"
                            >
                                <RefreshCw :class="hooks.loading.value && 'animate-spin'" />
                            </Button>
                        </TooltipTrigger>
                        <TooltipContent>Refresh</TooltipContent>
                    </Tooltip>
                    <Button size="sm" :disabled="isView" @click="add(null)"><Plus /> Add hook</Button>
                </div>
            </header>

            <p v-if="isView" class="rounded-md border border-warning/30 bg-warning/10 px-3 py-2 text-xs text-warning">
                {{ table }} is a view. Views can't be written to, so hooks attached here never run.
            </p>
            <p
                v-if="hooks.error.value"
                class="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-destructive"
                role="alert"
            >
                Couldn't load functions: {{ hooks.error.value }}
            </p>

            <!-- Lifecycle: before → [write] → after → [commit] → on -->
            <ol class="flex flex-wrap items-center gap-1.5 font-mono text-[11px] text-muted-foreground" aria-label="Write lifecycle">
                <template v-for="(step, i) in lifecycle" :key="step.label">
                    <ArrowRight v-if="i > 0" class="size-3 text-subtle-foreground" aria-hidden="true" />
                    <li
                        :class="
                            cn(
                                'rounded px-1.5 py-0.5',
                                step.marker ? 'text-subtle-foreground' : 'border bg-surface-2 text-foreground',
                                step.label === 'commit' && 'text-brand-text',
                            )
                        "
                    >
                        {{ step.label }}
                    </li>
                </template>
            </ol>

            <div class="grid gap-4 xl:grid-cols-3">
                <template v-for="phase in HOOK_PHASES" :key="phase">
                    <section :aria-labelledby="`phase-${phase}`" class="flex min-w-0 flex-col gap-2">
                        <div class="flex min-h-12 flex-col px-1">
                            <h3 :id="`phase-${phase}`" class="flex items-center gap-2 text-sm font-medium">
                                {{ PHASE_INFO[phase].title }}
                                <span class="font-mono text-[11px] font-normal text-subtle-foreground">{{ phase }}_*</span>
                            </h3>
                            <span class="text-[11px] leading-4 text-muted-foreground">
                                {{ PHASE_INFO[phase].when }}. {{ PHASE_INFO[phase].can }}
                            </span>
                        </div>

                        <div
                            v-for="op in HOOK_OPS"
                            :key="op"
                            role="group"
                            class="flex flex-col rounded-lg border bg-card"
                            :aria-label="eventLabel(eventFor(phase, op))"
                        >
                            <div class="flex items-center gap-2 border-b px-3 py-1.5">
                                <span class="text-[13px] font-medium">{{ opLabel[op] }}</span>
                                <span class="truncate font-mono text-[10px] text-subtle-foreground">{{ eventFor(phase, op) }}</span>
                                <span
                                    v-if="slots[eventFor(phase, op)].length"
                                    class="rounded-full bg-brand/10 px-1.5 text-[10px] font-medium text-brand-text tabular-nums"
                                    >{{ slots[eventFor(phase, op)].length }}</span
                                >
                                <Button
                                    variant="ghost"
                                    size="xs"
                                    class="ml-auto"
                                    :disabled="isView"
                                    :aria-label="`Add a ${eventFor(phase, op)} hook`"
                                    @click="add(eventFor(phase, op))"
                                >
                                    <Plus /> Add
                                </Button>
                            </div>

                            <div
                                v-if="!hooks.loaded.value"
                                class="flex items-center gap-2 px-3 py-2.5 text-xs text-muted-foreground"
                            >
                                <Loader2 class="size-3.5 animate-spin" /> Loading…
                            </div>
                            <p
                                v-else-if="!slots[eventFor(phase, op)].length"
                                class="px-3 py-2.5 text-xs leading-5 text-subtle-foreground"
                            >
                                {{ eventSummary(eventFor(phase, op)) }}
                            </p>
                            <ul v-else class="divide-y">
                                <li
                                    v-for="a in slots[eventFor(phase, op)]"
                                    :key="`${a.fn.id}-${a.table}`"
                                    :class="cn('flex items-center gap-2 px-3 py-2', !a.fn.enabled && 'opacity-60')"
                                >
                                    <Code2 class="size-3.5 shrink-0 text-muted-foreground" />
                                    <Link
                                        :href="hooks.editUrl(a.fn.slug)"
                                        class="min-w-0 truncate font-mono text-xs text-foreground hover:text-brand-text hover:underline"
                                        >{{ a.fn.slug }}</Link
                                    >
                                    <Badge v-if="a.table === '*'" variant="outline" title="Attached to every table"
                                        >all tables</Badge
                                    >
                                    <Tooltip v-if="a.fn.build_error">
                                        <TooltipTrigger as-child>
                                            <AlertTriangle class="size-3.5 shrink-0 text-destructive" aria-label="Build error" />
                                        </TooltipTrigger>
                                        <TooltipContent class="max-w-sm font-mono">{{ a.fn.build_error }}</TooltipContent>
                                    </Tooltip>
                                    <span class="ml-auto flex shrink-0 items-center gap-1.5">
                                        <Loader2
                                            v-if="busy?.startsWith(`${a.fn.id}:`)"
                                            class="size-3.5 animate-spin text-muted-foreground"
                                        />
                                        <Switch
                                            :model-value="a.fn.enabled"
                                            :aria-label="`${a.fn.enabled ? 'Disable' : 'Enable'} ${a.fn.slug}`"
                                            :disabled="!!busy"
                                            @update:model-value="toggle(a, $event)"
                                        />
                                        <DropdownMenu>
                                            <DropdownMenuTrigger as-child>
                                                <Button variant="ghost" size="icon-xs" :aria-label="`${a.fn.slug} options`"
                                                    ><MoreHorizontal
                                                /></Button>
                                            </DropdownMenuTrigger>
                                            <DropdownMenuContent align="end" class="w-52">
                                                <DropdownMenuItem as-child>
                                                    <Link :href="hooks.editUrl(a.fn.slug)"><Code2 /> Open in editor</Link>
                                                </DropdownMenuItem>
                                                <DropdownMenuSeparator />
                                                <DropdownMenuItem
                                                    class="text-destructive focus:text-destructive"
                                                    @select="remove(a)"
                                                >
                                                    <Unlink />
                                                    {{ a.table === '*' ? 'Remove from all tables' : 'Remove from this table' }}
                                                </DropdownMenuItem>
                                            </DropdownMenuContent>
                                        </DropdownMenu>
                                    </span>
                                </li>
                            </ul>
                        </div>
                    </section>
                </template>
            </div>

            <p class="text-xs text-muted-foreground">
                {{ total ? `${total} hook${total === 1 ? '' : 's'} run on ${table}.` : `No hooks on ${table} yet.` }}
                Disabling a function stops all of its hooks and its HTTP endpoint.
            </p>
        </div>

        <AddHookDialog v-model:open="addOpen" :table="table" :event="addEvent" />
    </div>
</template>
