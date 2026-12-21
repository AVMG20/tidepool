<script setup lang="ts">
import { AlertTriangle, Plus, Trash2 } from '@lucide/vue';
import { computed } from 'vue';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { cronHint, formatUTC, timeUntil } from '@/lib/cron';
import { cn } from '@/lib/utils';

const props = defineProps<{ hasJobFunc: boolean; enabled: boolean }>();
const schedules = defineModel<string[]>({ required: true });

const MAX = 10;
const hints = computed(() => schedules.value.map((s) => cronHint(s)));

function add() {
    schedules.value = [...schedules.value, '0 * * * *'];
}
function remove(i: number) {
    schedules.value = schedules.value.filter((_, j) => j !== i);
}
function update(i: number, value: string) {
    schedules.value = schedules.value.map((s, j) => (j === i ? value : s));
}
</script>

<template>
    <section class="flex flex-col gap-3" aria-labelledby="schedules-heading">
        <div class="flex flex-col gap-1">
            <h3 id="schedules-heading" class="text-sm font-medium">Schedules</h3>
            <p class="text-xs text-muted-foreground">
                Cron expressions in UTC. Each firing queues a job for this function's
                <code class="font-mono text-foreground">Job</code>, with the same retries and logs as
                <code class="font-mono text-foreground">ctx.Queue</code>. Changes apply when you save.
            </p>
        </div>

        <div
            v-if="schedules.length && !props.hasJobFunc"
            class="flex items-start gap-2 rounded-md border border-warning/30 bg-warning/5 px-3 py-2 text-xs text-warning"
            role="status"
        >
            <AlertTriangle class="mt-0.5 size-3.5 shrink-0" />
            <span>
                The source has no
                <code class="font-mono">func Job(ctx *tidepool.Context, job *tidepool.Job) error</code>, so saving will
                report a build error.
            </span>
        </div>

        <ul v-if="schedules.length" class="flex flex-col gap-2.5">
            <li v-for="(s, i) in schedules" :key="i" class="flex flex-col gap-1">
                <div class="flex items-center gap-2">
                    <Input
                        :model-value="s"
                        :aria-label="`Schedule ${i + 1}`"
                        :aria-invalid="!!hints[i]?.error"
                        placeholder="*/5 * * * *"
                        spellcheck="false"
                        autocomplete="off"
                        class="flex-1 font-mono text-xs"
                        @update:model-value="update(i, String($event))"
                    />
                    <Button
                        variant="ghost"
                        size="icon-sm"
                        :aria-label="`Remove schedule ${i + 1}`"
                        class="hover:text-destructive"
                        @click="remove(i)"
                    >
                        <Trash2 />
                    </Button>
                </div>
                <p v-if="hints[i]?.error" class="text-xs text-destructive">{{ hints[i]!.error }}</p>
                <p v-else-if="hints[i]" :class="cn('text-xs text-muted-foreground', !props.enabled && 'opacity-60')">
                    <span v-if="hints[i]!.description" class="text-foreground">{{ hints[i]!.description }}</span>
                    <template v-if="hints[i]!.next">
                        <span v-if="hints[i]!.description"> · </span>
                        <span :title="hints[i]!.next!.toLocaleString()">
                            next {{ formatUTC(hints[i]!.next!) }} ({{ timeUntil(hints[i]!.next) }})
                        </span>
                    </template>
                    <span v-if="!props.enabled"> · paused while the function is disabled</span>
                </p>
            </li>
        </ul>
        <p v-else class="rounded-md border border-dashed px-3 py-4 text-center text-xs text-muted-foreground">
            No schedules. Add one to run the Job on a timer, e.g. <code class="font-mono">*/15 * * * *</code> or
            <code class="font-mono">@daily</code>.
        </p>

        <div class="flex items-center justify-between gap-2">
            <Button variant="outline" size="sm" :disabled="schedules.length >= MAX" @click="add"
                ><Plus /> Add schedule</Button
            >
            <span class="text-[11px] text-subtle-foreground">minute · hour · day · month · weekday</span>
        </div>
    </section>
</template>
