<script setup lang="ts">
import { ListFilter, Plus, X } from '@lucide/vue';
import { ref, watch } from 'vue';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import type { Column } from '@/types';
import { FILTER_OPS, nextId, type FilterRule } from './editor';

const props = defineProps<{ columns: Column[] }>();
const model = defineModel<FilterRule[]>({ required: true });

const open = ref(false);
const draft = ref<FilterRule[]>([]);

watch(open, (o) => {
    if (o) draft.value = model.value.length ? model.value.map((f) => ({ ...f })) : [blank()];
});

function blank(): FilterRule {
    return { id: nextId(), column: props.columns[0]?.name ?? '', op: 'eq', value: '' };
}

function apply() {
    model.value = draft.value.filter((f) => f.column && (f.op === 'is' || f.value !== ''));
    open.value = false;
}

function clear() {
    model.value = [];
    open.value = false;
}

const placeholderFor = (f: FilterRule) =>
    f.op === 'is' ? 'null, true or false' : f.op === 'in' ? 'a, b, c' : f.op.endsWith('like') ? '%text%' : 'value';
</script>

<template>
    <Popover v-model:open="open">
        <PopoverTrigger as-child>
            <Button variant="outline" size="sm" :class="model.length ? 'border-brand/50 text-brand-text' : undefined">
                <ListFilter />
                {{ model.length ? `Filtered by ${model.length} rule${model.length > 1 ? 's' : ''}` : 'Filter' }}
            </Button>
        </PopoverTrigger>
        <PopoverContent align="start" class="w-[34rem] max-w-[95vw] p-0">
            <form novalidate @submit.prevent="apply">
                <div class="flex flex-col gap-2 p-3">
                    <p v-if="!draft.length" class="text-xs text-muted-foreground">No filters. Every row is shown.</p>
                    <div v-for="(f, i) in draft" :key="f.id" class="flex items-center gap-1.5">
                        <span class="w-10 shrink-0 text-right text-[11px] text-muted-foreground">{{ i === 0 ? 'where' : 'and' }}</span>
                        <Select v-model="f.column">
                            <SelectTrigger size="sm" class="w-36 font-mono text-xs" aria-label="Column"><SelectValue /></SelectTrigger>
                            <SelectContent>
                                <SelectItem v-for="c in columns" :key="c.name" :value="c.name" class="font-mono text-xs">{{ c.name }}</SelectItem>
                            </SelectContent>
                        </Select>
                        <Select v-model="f.op">
                            <SelectTrigger size="sm" class="w-32 text-xs" aria-label="Operator"><SelectValue /></SelectTrigger>
                            <SelectContent>
                                <SelectItem v-for="op in FILTER_OPS" :key="op.value" :value="op.value" class="text-xs">
                                    <span class="font-mono">{{ op.value }}</span>
                                    <span class="ml-1 text-muted-foreground">{{ op.hint }}</span>
                                </SelectItem>
                            </SelectContent>
                        </Select>
                        <Input v-model="f.value" :placeholder="placeholderFor(f)" class="h-7 flex-1 font-mono text-xs" aria-label="Value" />
                        <Button type="button" variant="ghost" size="icon-xs" aria-label="Remove filter" @click="draft.splice(i, 1)"><X /></Button>
                    </div>
                </div>
                <div class="flex items-center justify-between border-t px-3 py-2">
                    <Button type="button" variant="ghost" size="sm" @click="draft.push(blank())"><Plus /> Add filter</Button>
                    <div class="flex gap-1.5">
                        <Button v-if="model.length" type="button" variant="ghost" size="sm" @click="clear">Clear</Button>
                        <Button type="submit" size="sm">Apply</Button>
                    </div>
                </div>
            </form>
        </PopoverContent>
    </Popover>
</template>
