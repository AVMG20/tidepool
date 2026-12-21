<script setup lang="ts">
import { Plus, ShieldCheck, X } from '@lucide/vue';
import { computed, nextTick, ref, watch } from 'vue';
import { Button } from '@/components/ui/button';
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command';
import { Input } from '@/components/ui/input';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { RULE_INFO, buildRule, checkArg, ruleName, rulesFor, rulesSummary, type RuleInfo } from '@/lib/rules';
import type { Kind, Table } from '@/types';

/**
 * Edits a column's Laravel-style validation rules: removable chips, an
 * "Add rule" picker filtered by the column type, and an inline input for
 * rules that take an argument.
 */
const props = defineProps<{ kind: Kind; tables: Table[] }>();
const rules = defineModel<string[]>({ required: true });

const pickerOpen = ref(false);
const showAll = ref(false);
const pending = ref<RuleInfo | null>(null);
const arg = ref('');
const argError = ref<string | null>(null);
const existsTable = ref('');
const existsColumn = ref('');
const argInput = ref<InstanceType<typeof Input> | null>(null);

const used = computed(() => new Set(rules.value.map(ruleName)));
const available = computed(() => rulesFor(props.kind, showAll.value).filter((r) => !used.value.has(r.name)));
const existsColumns = computed(() => props.tables.find((t) => t.name === existsTable.value)?.columns ?? []);

watch(existsTable, () => {
    const cols = existsColumns.value;
    existsColumn.value = cols.find((c) => c.primary_key)?.name ?? cols[0]?.name ?? '';
});

function pick(info: RuleInfo) {
    pickerOpen.value = false;
    argError.value = null;
    if (info.param === 'none') {
        add(info.name);
        return;
    }
    pending.value = info;
    arg.value = '';
    existsTable.value = props.tables[0]?.name ?? '';
    void nextTick(() => (argInput.value?.$el as HTMLInputElement | undefined)?.focus());
}

function add(rule: string) {
    // `required` and `nullable` read best first, like Laravel's own examples.
    const first = ['required', 'nullable'];
    const next = [...rules.value, rule];
    next.sort((a, b) => Number(first.includes(ruleName(b))) - Number(first.includes(ruleName(a))));
    rules.value = next;
}

function confirmPending() {
    const info = pending.value;
    if (!info) return;
    const value = info.param === 'exists' ? [existsTable.value, existsColumn.value].filter(Boolean).join(',') : arg.value;
    const err = checkArg(info, value);
    if (err) {
        argError.value = err;
        return;
    }
    add(buildRule(info, value));
    pending.value = null;
}

/**
 * Adds the rule being typed, if any, so Save never drops it. Returns an
 * error message when the argument is invalid.
 */
function commitPending(): string | null {
    if (!pending.value) return null;
    confirmPending();
    return pending.value ? (argError.value ?? 'Finish or cancel the rule you are adding') : null;
}

defineExpose({ commitPending });

function remove(i: number) {
    rules.value = rules.value.filter((_, j) => j !== i);
}

function edit(i: number) {
    const rule = rules.value[i]!;
    const info = RULE_INFO[ruleName(rule)];
    if (!info || info.param === 'none') return;
    remove(i);
    pending.value = info;
    const value = rule.slice(info.name.length + 1);
    arg.value = value;
    if (info.param === 'exists') {
        const [t, c] = value.split(',');
        existsTable.value = t ?? '';
        void nextTick(() => (existsColumn.value = c ?? existsColumn.value));
    }
}
</script>

<template>
    <div class="flex min-w-0 flex-col gap-2">
        <div v-if="rules.length" class="flex flex-wrap gap-1.5">
            <span
                v-for="(rule, i) in rules"
                :key="rule + i"
                class="inline-flex max-w-full items-center gap-1 rounded-md border bg-surface-2 py-0.5 pr-0.5 pl-2 font-mono text-xs text-foreground"
            >
                <button
                    type="button"
                    class="min-w-0 truncate text-left"
                    :class="RULE_INFO[ruleName(rule)]?.param !== 'none' && 'hover:text-brand-text'"
                    :title="RULE_INFO[ruleName(rule)]?.description ?? rule"
                    @click="edit(i)"
                >
                    {{ rule }}
                </button>
                <button
                    type="button"
                    class="flex size-4 shrink-0 items-center justify-center rounded text-muted-foreground hover:bg-accent hover:text-foreground"
                    :aria-label="`Remove rule ${rule}`"
                    @click="remove(i)"
                >
                    <X class="size-3" />
                </button>
            </span>
        </div>
        <p v-else class="text-xs text-muted-foreground">No rules yet. Writes through REST, MCP and functions accept any value.</p>

        <div v-if="pending" class="flex flex-col gap-1.5 rounded-md border bg-surface-2 p-2.5">
            <div class="flex items-center justify-between gap-2">
                <span class="font-mono text-xs text-foreground">{{ pending.name }}</span>
                <span class="truncate text-[11px] text-muted-foreground">{{ pending.description }}</span>
            </div>
            <div class="flex min-w-0 items-center gap-1.5">
                <template v-if="pending.param === 'exists'">
                    <Select v-model="existsTable">
                        <SelectTrigger size="sm" class="min-w-0 flex-1 font-mono text-xs" aria-label="Table"><SelectValue placeholder="table" /></SelectTrigger>
                        <SelectContent>
                            <SelectItem v-for="t in tables" :key="t.name" :value="t.name" class="font-mono">{{ t.name }}</SelectItem>
                        </SelectContent>
                    </Select>
                    <Select v-model="existsColumn" :disabled="!existsTable">
                        <SelectTrigger size="sm" class="min-w-0 flex-1 font-mono text-xs" aria-label="Column"><SelectValue placeholder="column" /></SelectTrigger>
                        <SelectContent>
                            <SelectItem v-for="c in existsColumns" :key="c.name" :value="c.name" class="font-mono">{{ c.name }}</SelectItem>
                        </SelectContent>
                    </Select>
                </template>
                <Input
                    v-else
                    ref="argInput"
                    v-model="arg"
                    class="h-7 min-w-0 flex-1 font-mono text-xs"
                    :placeholder="pending.example"
                    :aria-label="`${pending.name} argument`"
                    :aria-invalid="!!argError"
                    @keydown.esc.prevent.stop="pending = null"
                    @keydown.enter.prevent.stop="confirmPending"
                />
                <Button type="button" size="sm" @click="confirmPending">Add</Button>
                <Button type="button" size="sm" variant="ghost" @click="pending = null">Cancel</Button>
            </div>
            <p v-if="argError" class="text-xs text-destructive" role="alert">{{ argError }}</p>
        </div>

        <div class="flex flex-wrap items-center justify-between gap-2">
            <Popover v-model:open="pickerOpen">
                <PopoverTrigger as-child>
                    <Button type="button" variant="outline" size="sm" :disabled="!!pending"><Plus /> Add rule</Button>
                </PopoverTrigger>
                <PopoverContent align="start" class="w-80 p-0">
                    <Command>
                        <CommandInput placeholder="Search rules…" />
                        <CommandList class="max-h-72">
                            <CommandEmpty>No matching rule.</CommandEmpty>
                            <CommandGroup :heading="showAll ? 'All rules' : `Rules for ${kind} columns`">
                                <CommandItem
                                    v-for="r in available"
                                    :key="r.name"
                                    :value="r.name"
                                    class="flex items-start gap-2"
                                    @select="pick(r)"
                                >
                                    <span class="flex min-w-0 flex-col">
                                        <span class="font-mono text-xs">{{ r.name }}{{ r.param !== 'none' ? `:${r.example ?? '…'}` : '' }}</span>
                                        <span class="text-[11px] text-muted-foreground">{{ r.description }}</span>
                                    </span>
                                </CommandItem>
                            </CommandGroup>
                        </CommandList>
                        <div class="border-t px-3 py-2">
                            <button type="button" class="text-xs text-muted-foreground hover:text-foreground" @click="showAll = !showAll">
                                {{ showAll ? `Only rules for ${kind} columns` : 'Show all rules' }}
                            </button>
                        </div>
                    </Command>
                </PopoverContent>
            </Popover>
            <span v-if="rules.length" class="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
                <ShieldCheck class="size-3.5 shrink-0 text-brand-text" />
                <span class="truncate font-mono">{{ rulesSummary(rules) }}</span>
            </span>
        </div>
    </div>
</template>
