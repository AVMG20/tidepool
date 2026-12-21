<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import JsonView from '@/components/JsonView.vue';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { cellText } from '@/lib/format';
import { cn } from '@/lib/utils';

/**
 * A read-only, dense results grid (SQL results, logs). Rows are arrays aligned
 * with `columns`. Long results render in pages of `pageSize` rows.
 */
const props = withDefaults(
    defineProps<{
        columns: string[];
        rows: unknown[][];
        class?: string;
        pageSize?: number;
        rowNumbers?: boolean;
    }>(),
    { pageSize: 500, rowNumbers: true },
);

const shown = ref(props.pageSize);
watch(
    () => props.rows,
    () => (shown.value = props.pageSize),
);
const visible = computed(() => props.rows.slice(0, shown.value));

function isComplex(v: unknown) {
    return v !== null && typeof v === 'object';
}
function isLong(v: unknown) {
    return isComplex(v) || (typeof v === 'string' && v.length > 60);
}
</script>

<template>
    <div :class="cn('min-h-0 overflow-auto', props.class)">
        <table class="w-max min-w-full border-separate border-spacing-0 font-mono text-xs">
            <thead class="sticky top-0 z-10 bg-surface">
                <tr>
                    <th
                        v-if="rowNumbers"
                        class="sticky left-0 z-10 w-10 border-r border-b bg-surface px-2 py-1.5 text-right font-normal text-subtle-foreground"
                    >
                        #
                    </th>
                    <th
                        v-for="(c, i) in columns"
                        :key="i"
                        scope="col"
                        class="border-r border-b px-3 py-1.5 text-left font-sans text-xs font-medium whitespace-nowrap text-muted-foreground"
                    >
                        {{ c }}
                    </th>
                </tr>
            </thead>
            <tbody>
                <tr v-for="(row, r) in visible" :key="r" class="hover:bg-accent/40">
                    <td
                        v-if="rowNumbers"
                        class="sticky left-0 border-r border-b bg-background px-2 py-1 text-right text-subtle-foreground tabular-nums"
                    >
                        {{ r + 1 }}
                    </td>
                    <td
                        v-for="(cell, c) in row"
                        :key="c"
                        class="max-w-[28rem] border-r border-b px-3 py-1 whitespace-nowrap"
                    >
                        <Popover v-if="isLong(cell)">
                            <PopoverTrigger as-child>
                                <button
                                    type="button"
                                    class="block max-w-full truncate text-left text-foreground hover:text-brand-text"
                                >
                                    {{ cellText(cell) }}
                                </button>
                            </PopoverTrigger>
                            <PopoverContent class="w-[32rem] max-w-[90vw] p-2" align="start">
                                <JsonView :value="cell" max-height="24rem" />
                            </PopoverContent>
                        </Popover>
                        <span
                            v-else
                            :class="
                                cell === null || cell === undefined
                                    ? 'text-subtle-foreground italic'
                                    : typeof cell === 'number'
                                      ? 'text-info'
                                      : typeof cell === 'boolean'
                                        ? 'text-brand-text'
                                        : 'text-foreground'
                            "
                            >{{ cellText(cell) }}</span
                        >
                    </td>
                </tr>
            </tbody>
        </table>
        <div v-if="rows.length > shown" class="flex items-center justify-center gap-3 border-b p-3 text-xs text-muted-foreground">
            Showing {{ shown }} of {{ rows.length }} rows
            <button type="button" class="text-brand-text hover:underline" @click="shown += pageSize">Show more</button>
        </div>
    </div>
</template>
