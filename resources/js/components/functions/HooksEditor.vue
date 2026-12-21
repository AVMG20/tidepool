<script setup lang="ts">
import { AlertTriangle, Plus, Trash2 } from '@lucide/vue';
import { Button } from '@/components/ui/button';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { HOOK_EVENTS, type FunctionHook } from '@/types';

defineProps<{ tables: string[]; hasHookFunc: boolean }>();
const hooks = defineModel<FunctionHook[]>({ required: true });

function add() {
    hooks.value = [...hooks.value, { table: '*', event: 'before_insert' }];
}
function remove(i: number) {
    hooks.value = hooks.value.filter((_, j) => j !== i);
}
function update(i: number, patch: Partial<FunctionHook>) {
    hooks.value = hooks.value.map((h, j) => (j === i ? { ...h, ...patch } : h));
}
</script>

<template>
    <div class="flex flex-col gap-4 p-4">
        <div class="flex flex-col gap-1">
            <h3 class="text-sm font-medium">Hooks</h3>
            <p class="text-xs text-muted-foreground">
                Run this function's <code class="font-mono text-foreground">Hook</code> on row writes.
                <strong class="font-medium text-foreground">before_*</strong> runs in the write's transaction before the
                row is written and can change or reject it. <strong class="font-medium text-foreground">after_*</strong>
                runs in the same transaction after the row is written; rejecting rolls everything back.
                <strong class="font-medium text-foreground">on_*</strong> runs after commit, asynchronously. Changes apply
                when you save.
            </p>
        </div>

        <div
            v-if="hooks.length && !hasHookFunc"
            class="flex items-start gap-2 rounded-md border border-warning/30 bg-warning/5 px-3 py-2 text-xs text-warning"
            role="status"
        >
            <AlertTriangle class="mt-0.5 size-3.5 shrink-0" />
            <span>
                The source has no <code class="font-mono">func Hook(ctx *tidepool.Context, w *tidepool.Write) error</code>,
                so saving will report a build error.
            </span>
        </div>

        <ul v-if="hooks.length" class="flex flex-col gap-2">
            <li v-for="(h, i) in hooks" :key="i" class="flex items-center gap-2">
                <Select :model-value="h.table" @update:model-value="update(i, { table: String($event) })">
                    <SelectTrigger class="w-0 flex-1 font-mono text-xs" :aria-label="`Table for hook ${i + 1}`">
                        <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                        <SelectItem value="*" class="font-mono text-xs">* every table</SelectItem>
                        <SelectItem
                            v-for="t in tables.includes(h.table) || h.table === '*' ? tables : [h.table, ...tables]"
                            :key="t"
                            :value="t"
                            class="font-mono text-xs"
                            >{{ t }}</SelectItem
                        >
                    </SelectContent>
                </Select>
                <Select :model-value="h.event" @update:model-value="update(i, { event: String($event) })">
                    <SelectTrigger class="w-0 flex-1 font-mono text-xs" :aria-label="`Event for hook ${i + 1}`">
                        <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                        <SelectItem v-for="e in HOOK_EVENTS" :key="e" :value="e" class="font-mono text-xs">{{ e }}</SelectItem>
                    </SelectContent>
                </Select>
                <Button variant="ghost" size="icon-sm" :aria-label="`Remove hook ${i + 1}`" class="hover:text-destructive" @click="remove(i)">
                    <Trash2 />
                </Button>
            </li>
        </ul>
        <p v-else class="rounded-md border border-dashed px-3 py-5 text-center text-xs text-muted-foreground">
            No hooks. This function only runs when called over HTTP.
        </p>

        <Button variant="outline" size="sm" class="self-start" @click="add"><Plus /> Add hook</Button>
    </div>
</template>
