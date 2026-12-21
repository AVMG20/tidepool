<script setup lang="ts">
import { ArrowRight, Globe, Loader2, Zap } from '@lucide/vue';
import { computed, onMounted } from 'vue';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { HOOK_EVENTS } from '@/types';
import { eventLabel } from './templates';
import { useHooks } from './useHooks';

/** Overview card: the project's business rules, as hooks per table plus HTTP functions. */
const props = defineProps<{ projectRef: string; firstTable?: string | null }>();

const hooks = useHooks();
onMounted(() => void hooks.refresh());

const order = (e: string) => HOOK_EVENTS.indexOf(e as (typeof HOOK_EVENTS)[number]);
const groups = computed(() =>
    [...hooks.byTable.value.entries()]
        .sort(([a], [b]) => (a === '*' ? -1 : b === '*' ? 1 : a.localeCompare(b)))
        .map(([table, list]) => ({ table, list: [...list].sort((x, y) => order(x.event) - order(y.event)) })),
);
const httpCount = computed(() => hooks.functions.value.filter((f) => f.http).length);
const addHref = computed(() =>
    props.firstTable
        ? `/project/${props.projectRef}/editor/${encodeURIComponent(props.firstTable)}?view=hooks`
        : `/project/${props.projectRef}/editor`,
);
</script>

<template>
    <div class="flex flex-col overflow-hidden rounded-lg border bg-card">
        <div v-if="!hooks.loaded.value" class="flex items-center gap-2 px-4 py-5 text-xs text-muted-foreground">
            <Loader2 class="size-3.5 animate-spin" /> Loading functions…
        </div>
        <div v-else-if="!groups.length" class="flex flex-col items-start gap-2 px-4 py-4">
            <p class="text-sm text-foreground">No table hooks yet.</p>
            <p class="text-xs text-muted-foreground">
                Hooks are Go functions that validate, enrich and react to every write, so your rules hold no matter who
                writes: an app, an agent or the dashboard.
            </p>
            <Button size="sm" variant="outline" as-child class="mt-1">
                <Link :href="addHref"><Zap /> Add a hook</Link>
            </Button>
        </div>
        <ul v-else class="divide-y">
            <li v-for="g in groups" :key="g.table" class="flex flex-col gap-1.5 px-4 py-2.5">
                <div class="flex items-center gap-2">
                    <Zap class="size-3.5 text-brand-text" />
                    <span v-if="g.table === '*'" class="text-xs text-muted-foreground">Every table</span>
                    <Link
                        v-else
                        :href="hooks.hooksUrl(g.table)"
                        class="font-mono text-xs text-foreground hover:text-brand-text hover:underline"
                        >{{ g.table }}</Link
                    >
                    <span class="ml-auto text-[11px] text-subtle-foreground tabular-nums">{{ g.list.length }}</span>
                </div>
                <div class="flex flex-wrap gap-1 pl-5">
                    <Link
                        v-for="a in g.list"
                        :key="`${a.fn.id}-${a.event}`"
                        :href="hooks.editUrl(a.fn.slug)"
                        :title="`${eventLabel(a.event)} → ${a.fn.slug}`"
                        :class="
                            cn(
                                'inline-flex items-center gap-1 rounded border bg-surface-2 px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground hover:border-border-strong hover:text-foreground',
                                !a.fn.enabled && 'line-through opacity-60',
                            )
                        "
                    >
                        <span class="text-brand-text">{{ a.event }}</span> {{ a.fn.slug }}
                    </Link>
                </div>
            </li>
        </ul>
        <Link
            :href="`/project/${projectRef}/functions`"
            class="flex items-center gap-2 border-t bg-surface-2 px-4 py-2 text-xs text-muted-foreground hover:text-foreground"
        >
            <Globe class="size-3.5" />
            {{ httpCount }} HTTP function{{ httpCount === 1 ? '' : 's' }}
            <ArrowRight class="ml-auto size-3.5" />
        </Link>
    </div>
</template>
