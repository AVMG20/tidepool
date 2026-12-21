<script setup lang="ts">
import { usePage } from '@inertiajs/vue3';
import { ChevronRight, Eye, EyeOff, Zap, Fingerprint, Lock, KeyRound, Link2, ListTree, MoreHorizontal, Plus, ShieldCheck, Clock, Table2, Trash2, UserRound } from '@lucide/vue';
import { ref } from 'vue';
import CodeBlock from '@/components/CodeBlock.vue';
import TypeBadge from '@/components/TypeBadge.vue';
import { Button } from '@/components/ui/button';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { friendlyDefault } from '@/components/table-editor/editor';
import { pluralize } from '@/lib/format';
import type { Index, ProjectProps, Table } from '@/types';
import { droppable, originLabel } from './schema';

defineProps<{ table: Table; highlight?: string; hookCount?: number | null }>();
const emit = defineEmits<{ createIndex: [table: string]; dropIndex: [index: Index]; focusTable: [name: string] }>();

const page = usePage<ProjectProps>();
const showSql = ref(false);
</script>

<template>
    <article :id="`table-${table.name}`" class="flex scroll-mt-4 flex-col overflow-hidden rounded-lg border bg-card">
        <header class="flex items-center gap-2 border-b bg-surface-2 px-3 py-2">
            <component :is="table.type === 'view' ? Eye : Table2" class="size-4 shrink-0 text-muted-foreground" />
            <h3 class="truncate font-mono text-sm font-medium">{{ table.name }}</h3>
            <span v-if="table.type === 'view'" class="rounded border px-1 text-[10px] text-muted-foreground">view</span>
            <span class="ml-auto shrink-0 text-[11px] text-muted-foreground tabular-nums">{{ pluralize(table.row_count, 'row') }}</span>
            <Tooltip v-if="table.type !== 'view' && hookCount !== null && hookCount !== undefined">
                <TooltipTrigger as-child>
                    <Link
                        :href="`/project/${page.props.project.ref}/editor/${encodeURIComponent(table.name)}?view=hooks`"
                        :class="[
                            'inline-flex h-5 shrink-0 items-center gap-0.5 rounded border px-1 text-[10px] tabular-nums hover:border-border-strong',
                            hookCount ? 'border-brand/30 bg-brand/10 text-brand-text' : 'text-subtle-foreground',
                        ]"
                        :aria-label="`${hookCount} hooks on ${table.name}`"
                    >
                        <Zap class="size-3" /> {{ hookCount }}
                    </Link>
                </TooltipTrigger>
                <TooltipContent>{{ hookCount ? `${hookCount} hook${hookCount === 1 ? '' : 's'} on ${table.name}` : `Add hooks to ${table.name}` }}</TooltipContent>
            </Tooltip>
            <DropdownMenu>
                <DropdownMenuTrigger as-child>
                    <Button variant="ghost" size="icon-xs" :aria-label="`${table.name} options`"><MoreHorizontal /></Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" class="w-48">
                    <DropdownMenuItem as-child>
                        <Link :href="`/project/${page.props.project.ref}/editor/${encodeURIComponent(table.name)}`"><Table2 /> Open in table editor</Link>
                    </DropdownMenuItem>
                    <DropdownMenuItem v-if="table.type !== 'view'" as-child>
                        <Link :href="`/project/${page.props.project.ref}/editor/${encodeURIComponent(table.name)}?view=hooks`"><Zap /> Hooks</Link>
                    </DropdownMenuItem>
                    <DropdownMenuItem v-if="table.type !== 'view'" @select="emit('createIndex', table.name)"><Plus /> Create index</DropdownMenuItem>
                    <DropdownMenuItem @select="showSql = !showSql"><ListTree /> {{ showSql ? 'Hide' : 'Show' }} definition</DropdownMenuItem>
                </DropdownMenuContent>
            </DropdownMenu>
        </header>

        <ul class="divide-y text-xs">
            <li v-for="c in table.columns" :key="c.name" class="flex min-h-8 items-center gap-2 px-3 py-1.5">
                <span class="flex w-4 shrink-0 justify-center">
                    <KeyRound v-if="c.primary_key" class="size-3 text-warning" aria-label="Primary key" />
                    <Link2 v-else-if="c.references" class="size-3 text-info" aria-label="Foreign key" />
                    <Fingerprint v-else-if="c.unique" class="size-3 text-muted-foreground" aria-label="Unique" />
                </span>
                <span class="min-w-0 truncate font-mono text-foreground">{{ c.name }}</span>
                <TypeBadge :column="c" class="shrink-0" />
                <span class="ml-auto flex shrink-0 flex-wrap items-center justify-end gap-1">
                    <span v-if="c.primary_key" class="rounded border border-warning/30 bg-warning/10 px-1 text-[10px] text-warning">PK</span>
                    <button
                        v-if="c.references"
                        type="button"
                        class="rounded border border-info/30 bg-info/10 px-1 font-mono text-[10px] text-info hover:bg-info/20"
                        :title="`References ${c.references.table}.${c.references.column}${c.references.on_delete ? ` on delete ${c.references.on_delete}` : ''}`"
                        @click="emit('focusTable', c.references.table)"
                    >
                        → {{ c.references.table }}.{{ c.references.column }}
                    </button>
                    <span v-if="c.unique && !c.primary_key" class="rounded border px-1 text-[10px] text-muted-foreground">unique</span>
                    <span v-if="c.not_null && !c.primary_key" class="rounded border px-1 text-[10px] text-muted-foreground">not null</span>
                    <span
                        v-if="c.hidden"
                        class="inline-flex items-center gap-0.5 rounded border px-1 text-[10px] text-muted-foreground"
                        title="Hidden from clients: only the service role, the dashboard and hooks can read it"
                        ><EyeOff class="size-2.5" /> hidden</span
                    >
                    <span
                        v-if="c.read_only"
                        class="inline-flex items-center gap-0.5 rounded border px-1 text-[10px] text-muted-foreground"
                        title="Read-only for clients: only hooks and the service role can set it"
                        ><Lock class="size-2.5" /> read-only</span
                    >
                    <span
                        v-if="c.owner"
                        class="inline-flex items-center gap-0.5 rounded border border-brand/30 bg-brand/10 px-1 text-[10px] text-brand-text"
                        title="Owner: set to the signed-in user on insert; clients only see and change their own rows"
                        ><UserRound class="size-2.5" /> owner</span
                    >
                    <span
                        v-if="c.auto"
                        class="inline-flex items-center gap-0.5 rounded border px-1 text-[10px] text-muted-foreground"
                        :title="c.auto === 'updated' ? 'Set on insert and on every update' : 'Set on insert'"
                        ><Clock class="size-2.5" /> {{ c.auto === 'updated' ? 'auto-updated' : 'auto-created' }}</span
                    >
                    <Tooltip v-if="c.rules?.length">
                        <TooltipTrigger as-child>
                            <span class="inline-flex items-center gap-0.5 rounded border border-brand/30 bg-brand/10 px-1 text-[10px] text-brand-text"
                                ><ShieldCheck class="size-2.5" /> {{ c.rules.length }} {{ c.rules.length === 1 ? 'rule' : 'rules' }}</span
                            >
                        </TooltipTrigger>
                        <TooltipContent class="max-w-xs font-mono">{{ c.rules.join(' · ') }}</TooltipContent>
                    </Tooltip>
                    <Tooltip v-if="c.default !== null">
                        <TooltipTrigger as-child>
                            <span class="max-w-28 truncate rounded border px-1 font-mono text-[10px] text-muted-foreground">= {{ friendlyDefault(c.default) }}</span>
                        </TooltipTrigger>
                        <TooltipContent class="font-mono">DEFAULT {{ c.default }}</TooltipContent>
                    </Tooltip>
                </span>
            </li>
        </ul>

        <div v-if="table.indexes?.length" class="border-t bg-surface/50 px-3 py-2">
            <div class="label-xs mb-1.5">Indexes</div>
            <ul class="flex flex-col gap-1">
                <li v-for="ix in table.indexes" :key="ix.name" class="group flex items-center gap-2 text-xs">
                    <ChevronRight class="size-3 shrink-0 text-subtle-foreground" />
                    <span class="truncate font-mono text-foreground" :title="ix.name">{{ ix.name }}</span>
                    <span class="truncate font-mono text-muted-foreground">({{ ix.columns.join(', ') }})</span>
                    <span class="ml-auto shrink-0 text-[10px] text-muted-foreground">{{ originLabel(ix) }}</span>
                    <Button
                        v-if="droppable(ix)"
                        variant="ghost"
                        size="icon-xs"
                        class="opacity-0 group-hover:opacity-100 focus-visible:opacity-100"
                        :aria-label="`Drop index ${ix.name}`"
                        @click="emit('dropIndex', ix)"
                    >
                        <Trash2 />
                    </Button>
                </li>
            </ul>
        </div>

        <div v-if="showSql" class="border-t p-2">
            <CodeBlock :code="table.sql || '-- no SQL recorded'" language="sql" bare class="max-h-72 overflow-auto" wrap />
        </div>
    </article>
</template>
