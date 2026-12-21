<script setup lang="ts">
import { ArrowDownWideNarrow, ArrowUpDown, Plus, X } from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import type { Column } from '@/types';
import type { SortRule } from './editor';

const props = defineProps<{ columns: Column[] }>();
const model = defineModel<SortRule[]>({ required: true });

const open = ref(false);
const draft = ref<SortRule[]>([]);
watch(open, (o) => {
    if (o) draft.value = model.value.map((s) => ({ ...s }));
});

const unused = computed(() => props.columns.filter((c) => !draft.value.some((s) => s.column === c.name)));

function add() {
    const c = unused.value[0];
    if (c) draft.value.push({ column: c.name, ascending: true });
}

function apply() {
    model.value = draft.value.filter((s) => s.column);
    open.value = false;
}
</script>

<template>
    <Popover v-model:open="open">
        <PopoverTrigger as-child>
            <Button variant="outline" size="sm" :class="model.length ? 'border-brand/50 text-brand-text' : undefined">
                <component :is="model.length ? ArrowDownWideNarrow : ArrowUpDown" />
                {{ model.length ? `Sorted by ${model.length} rule${model.length > 1 ? 's' : ''}` : 'Sort' }}
            </Button>
        </PopoverTrigger>
        <PopoverContent align="start" class="w-[24rem] max-w-[95vw] p-0">
            <form novalidate @submit.prevent="apply">
                <div class="flex flex-col gap-2 p-3">
                    <p v-if="!draft.length" class="text-xs text-muted-foreground">No sorting. Rows come back in storage order.</p>
                    <div v-for="(s, i) in draft" :key="i" class="flex items-center gap-1.5">
                        <span class="w-12 shrink-0 text-right text-[11px] text-muted-foreground">{{ i === 0 ? 'sort by' : 'then by' }}</span>
                        <Select v-model="s.column">
                            <SelectTrigger size="sm" class="flex-1 font-mono text-xs" aria-label="Column"><SelectValue /></SelectTrigger>
                            <SelectContent>
                                <SelectItem v-for="c in columns" :key="c.name" :value="c.name" class="font-mono text-xs">{{ c.name }}</SelectItem>
                            </SelectContent>
                        </Select>
                        <div class="flex h-7 overflow-hidden rounded-md border text-xs" role="group" aria-label="Direction">
                            <button type="button" :class="['px-2', s.ascending ? 'bg-accent text-foreground' : 'text-muted-foreground']" :aria-pressed="s.ascending" @click="s.ascending = true">asc</button>
                            <button type="button" :class="['border-l px-2', !s.ascending ? 'bg-accent text-foreground' : 'text-muted-foreground']" :aria-pressed="!s.ascending" @click="s.ascending = false">desc</button>
                        </div>
                        <Button type="button" variant="ghost" size="icon-xs" aria-label="Remove sort" @click="draft.splice(i, 1)"><X /></Button>
                    </div>
                </div>
                <div class="flex items-center justify-between border-t px-3 py-2">
                    <Button type="button" variant="ghost" size="sm" :disabled="!unused.length" @click="add"><Plus /> Add sort</Button>
                    <div class="flex gap-1.5">
                        <Button v-if="model.length" type="button" variant="ghost" size="sm" @click="model = []; open = false">Clear</Button>
                        <Button type="submit" size="sm">Apply</Button>
                    </div>
                </div>
            </form>
        </PopoverContent>
    </Popover>
</template>
