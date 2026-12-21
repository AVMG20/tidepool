<script setup lang="ts">
import { ArrowRight, BookOpen, UserRound, Plus, RefreshCw, Zap } from '@lucide/vue';
import { computed, onMounted, ref } from 'vue';
import { Button } from '@/components/ui/button';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { confirm } from '@/composables/useConfirm';
import { cn } from '@/lib/utils';
import type { HookEvent } from '@/types';
import AddHookDialog from './AddHookDialog.vue';
import HookSlot from './HookSlot.vue';
import { HOOK_OPS, HOOK_PHASES, PHASE_INFO, READ_INFO, eventFor, eventLabel, type HookOp } from './templates';
import { useHooks, type Attachment } from './useHooks';

const props = defineProps<{
    table: string;
    isView?: boolean;
    /** The table's owner column, which scopes client reads without a hook. */
    owner?: string | null;
}>();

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

/** Reads: read scope → query. Writes: before → write → after → commit → on. Markers are what Tidepool does. */
const lifecycles = [
    {
        name: 'Reads',
        steps: [
            { label: 'read scope', marker: false },
            { label: 'query', marker: true },
        ],
    },
    {
        name: 'Writes',
        steps: [
            { label: 'before', marker: false },
            { label: 'write', marker: true },
            { label: 'after', marker: false },
            { label: 'commit', marker: true },
            { label: 'on', marker: false },
        ],
    },
];
const opLabel: Record<HookOp, string> = { select: 'Select', insert: 'Insert', update: 'Update', delete: 'Delete' };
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
                        or another function. Each write passes through three phases; raw SQL skips them. A read hook
                        decides which rows clients can see.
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
                {{ table }} is a view. Views can't be written to, so write hooks attached here never run; a read hook still scopes what clients read.
            </p>
            <p
                v-if="hooks.error.value"
                class="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-destructive"
                role="alert"
            >
                Couldn't load functions: {{ hooks.error.value }}
            </p>

            <!-- Lifecycles: read scope → [query]; before → [write] → after → [commit] → on -->
            <div class="flex flex-wrap items-center gap-x-4 gap-y-2">
                <ol
                    v-for="cycle in lifecycles"
                    :key="cycle.name"
                    class="flex flex-wrap items-center gap-1.5 font-mono text-[11px] text-muted-foreground"
                    :aria-label="`${cycle.name} lifecycle`"
                >
                    <span class="mr-0.5 font-sans text-[11px] text-subtle-foreground">{{ cycle.name }}</span>
                    <template v-for="(step, i) in cycle.steps" :key="step.label">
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
            </div>

            <section aria-labelledby="phase-read" class="grid gap-4 xl:grid-cols-3">
                <div class="flex min-w-0 flex-col gap-2">
                    <div class="flex min-h-12 flex-col px-1">
                        <h3 id="phase-read" class="flex items-center gap-2 text-sm font-medium">
                            {{ READ_INFO.title }}
                            <span class="font-mono text-[11px] font-normal text-subtle-foreground">before_select</span>
                        </h3>
                        <span class="text-[11px] leading-4 text-muted-foreground">{{ READ_INFO.when }}. {{ READ_INFO.can }}</span>
                    </div>
                    <HookSlot
                        event="before_select"
                        :title="opLabel.select"
                        :attachments="slots.before_select"
                        :busy="busy"
                        @add="add"
                        @toggle="toggle"
                        @remove="remove"
                    />
                </div>
                <div v-if="!isView" class="flex min-w-0 flex-col gap-2 xl:col-span-2 xl:pt-14">
                    <div class="flex items-start gap-2.5 rounded-lg border border-dashed px-3 py-2.5 text-xs leading-5 text-muted-foreground">
                        <UserRound class="mt-0.5 size-3.5 shrink-0 text-subtle-foreground" />
                        <p v-if="owner">
                            <span class="font-mono text-foreground">{{ owner }}</span> is the owner column: clients only
                            read, update and delete their own rows, and new rows belong to the signed-in user. A read
                            hook narrows this further.
                        </p>
                        <p v-else>
                            No code needed for "only your own rows": open a text or uuid column such as
                            <span class="font-mono text-foreground">user_id</span> and turn on
                            <span class="text-foreground">Owner</span>. Without an owner column or a read hook, every client
                            can read every row.
                        </p>
                    </div>
                </div>
            </section>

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

                        <HookSlot
                            v-for="op in HOOK_OPS"
                            :key="op"
                            :event="eventFor(phase, op)"
                            :title="opLabel[op]"
                            :attachments="slots[eventFor(phase, op)]"
                            :is-view="isView"
                            :busy="busy"
                            @add="add"
                            @toggle="toggle"
                            @remove="remove"
                        />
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
