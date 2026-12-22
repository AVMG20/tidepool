<script setup lang="ts">
import { usePage } from '@inertiajs/vue3';
import { Copy, KeyRound, Link2, Loader2, Trash2 } from '@lucide/vue';
import { computed, nextTick, reactive, ref, useTemplateRef, watch } from 'vue';
import { toast } from 'vue-sonner';
import JsonView from '@/components/JsonView.vue';
import TypeBadge from '@/components/TypeBadge.vue';
import { Button } from '@/components/ui/button';
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useCopy } from '@/composables/useCopy';
import type { Column, ProjectProps, Table } from '@/types';
import { friendlyDefault, isAutoFilled, isUsersTable, parseInput, primaryKey, toInput, type RowData } from './editor';
import ValueInput from './ValueInput.vue';

const props = defineProps<{ table: Table; row: RowData | null; readonly?: boolean }>();
const open = defineModel<boolean>('open', { required: true });
const emit = defineEmits<{
    insert: [values: RowData, done: (ok: boolean, fields?: Record<string, string[]>) => void];
    update: [row: RowData, values: RowData, done: (ok: boolean, fields?: Record<string, string[]>) => void];
    delete: [row: RowData];
}>();

const values = reactive<Record<string, string | null>>({});
const touched = reactive(new Set<string>());
const errors = reactive<Record<string, string>>({});
const form = useTemplateRef('form');
const saving = ref(false);
const tab = ref('form');
const { copy } = useCopy();
const page = usePage<ProjectProps>();
const isInsert = computed(() => props.row === null);
const pk = computed(() => primaryKey(props.table));
const usersTable = computed(() => isUsersTable(props.table));

watch(
    open,
    (o) => {
        if (!o) return;
        tab.value = 'form';
        touched.clear();
        for (const k of Object.keys(errors)) delete errors[k];
        for (const c of props.table.columns) {
            const v = props.row ? props.row[c.name] : undefined;
            values[c.name] = props.row ? (v === null || v === undefined ? null : toInput(c.kind, v)) : '';
        }
    },
    { immediate: true },
);

function placeholder(c: Column) {
    if (!isInsert.value) return undefined;
    if (c.auto) return 'Set automatically';
    if (c.primary_key && c.kind === 'integer' && c.default === null) return 'Generated automatically';
    const d = friendlyDefault(c.default);
    return d !== null ? `Default: ${d}` : c.not_null ? 'Required' : 'NULL';
}

function setValue(c: Column, v: string | null) {
    values[c.name] = v;
    touched.add(c.name);
    delete errors[c.name];
}

function collect(): RowData | null {
    const out: RowData = {};
    let ok = true;
    for (const c of props.table.columns) {
        const raw = values[c.name] ?? null;
        if (isInsert.value) {
            if (!touched.has(c.name) && (raw === '' || raw === null)) continue;
            if (raw === '' && isAutoFilled(c)) continue;
        } else {
            const before = props.row?.[c.name];
            const beforeText = before === null || before === undefined ? null : toInput(c.kind, before);
            if (raw === beforeText) continue;
        }
        if (raw === null || (raw === '' && c.kind !== 'text')) {
            out[c.name] = null;
            continue;
        }
        try {
            out[c.name] = parseInput(c.kind, raw);
        } catch (e) {
            errors[c.name] = (e as Error).message;
            ok = false;
        }
    }
    return ok ? out : null;
}

async function showFirstError() {
    await nextTick();
    form.value?.querySelector('[role="alert"]')?.scrollIntoView({ block: 'center' });
}

function submit() {
    if (props.readonly) return;
    const data = collect();
    if (!data) return showFirstError();
    if (!isInsert.value && !Object.keys(data).length) {
        open.value = false;
        return;
    }
    saving.value = true;
    const done = (ok: boolean, fields?: Record<string, string[]>) => {
        saving.value = false;
        if (ok) {
            open.value = false;
            return;
        }
        if (fields) {
            for (const [name, msgs] of Object.entries(fields)) errors[name] = msgs.join(' ');
            tab.value = 'form';
            showFirstError();
        }
    };
    if (props.row) emit('update', props.row, data, done);
    else emit('insert', data, done);
}

const rowJson = computed(() => JSON.stringify(props.row ?? {}, null, 2));
const restFilter = computed(() =>
    props.row ? pk.value.map((k) => `${encodeURIComponent(k)}=eq.${encodeURIComponent(String(props.row?.[k]))}`).join('&') : '',
);
</script>

<template>
    <Sheet v-model:open="open">
        <SheetContent class="w-full gap-0 sm:max-w-xl">
            <form ref="form" novalidate class="flex h-full min-h-0 flex-col" @submit.prevent="submit">
                <SheetHeader class="border-b">
                    <SheetTitle>
                        {{ isInsert ? `Insert row into ${table.name}` : `${table.name} row` }}
                        <span v-if="!isInsert && pk.length" class="ml-1 font-mono text-sm font-normal text-muted-foreground">
                            {{ pk.map((k) => row?.[k]).join(', ') }}
                        </span>
                    </SheetTitle>
                    <SheetDescription>
                        {{
                            isInsert
                                ? 'Leave a field empty to use its default. Hooks run exactly as they would for a REST insert.'
                                : readonly
                                  ? 'This row is read-only.'
                                  : 'Only the fields you change are sent. Before-update hooks may still reject the write.'
                        }}
                    </SheetDescription>
                    <slot v-if="row" name="links" :row="row" />
                </SheetHeader>

                <Tabs v-model="tab" class="flex min-h-0 flex-1 flex-col gap-0">
                    <div v-if="!isInsert" class="flex items-center justify-between border-b px-4 py-2">
                        <TabsList>
                            <TabsTrigger value="form">Fields</TabsTrigger>
                            <TabsTrigger value="json">JSON</TabsTrigger>
                        </TabsList>
                        <div class="flex gap-1">
                            <Button type="button" variant="ghost" size="sm" @click="copy(rowJson, 'Row copied as JSON')"><Copy /> Copy JSON</Button>
                            <Button
                                v-if="restFilter"
                                type="button"
                                variant="ghost"
                                size="sm"
                                @click="copy(`${page.props.project.api_url}/rest/v1/${page.props.project.ref}/${encodeURIComponent(table.name)}?${restFilter}`, 'REST URL copied')"
                            >
                                <Link2 /> REST URL
                            </Button>
                        </div>
                    </div>

                    <TabsContent value="form" class="mt-0 min-h-0 flex-1 overflow-y-auto">
                        <div class="flex flex-col divide-y">
                            <div v-for="c in table.columns" :key="c.name" class="flex flex-col gap-1.5 px-4 py-3">
                                <div class="flex items-center gap-2">
                                    <label :for="`row-${c.name}`" class="font-mono text-xs text-foreground">{{ c.name }}</label>
                                    <TypeBadge :column="c" />
                                    <KeyRound v-if="c.primary_key" class="size-3 text-warning" aria-label="Primary key" />
                                    <span v-if="c.references" class="font-mono text-[10px] text-muted-foreground">→ {{ c.references.table }}.{{ c.references.column }}</span>
                                    <span v-if="c.not_null && !c.primary_key" class="text-[10px] text-muted-foreground">required</span>
                                    <button
                                        v-if="
                                            !readonly && !c.auto && !c.system && !c.not_null && values[c.name] !== null
                                        "
                                        type="button"
                                        class="ml-auto text-[11px] text-muted-foreground hover:text-foreground"
                                        @click="setValue(c, null)"
                                    >
                                        Set NULL
                                    </button>
                                    <span v-else-if="values[c.name] === null" class="ml-auto font-mono text-[11px] text-subtle-foreground italic">NULL</span>
                                </div>
                                <ValueInput
                                    :id="`row-${c.name}`"
                                    :model-value="values[c.name] ?? null"
                                    :column="c"
                                    :disabled="readonly || !!c.auto || !!c.system"
                                    :placeholder="placeholder(c)"
                                    @update:model-value="setValue(c, $event)"
                                />
                                <p v-if="errors[c.name]" class="text-xs text-destructive" role="alert">
                                    {{ errors[c.name] }}
                                </p>
                                <p v-else-if="c.system" class="text-[11px] text-subtle-foreground">
                                    Kept in sync by Tidepool Auth.
                                </p>
                                <p v-else-if="c.auto" class="text-[11px] text-subtle-foreground">
                                    {{ c.auto === 'updated' ? 'Set automatically on insert and on every update.' : 'Set automatically on insert.' }}
                                </p>
                                <p v-else-if="c.rules?.length && !readonly" class="truncate font-mono text-[11px] text-subtle-foreground" :title="c.rules.join(' · ')">
                                    {{ c.rules.join(' · ') }}
                                </p>
                            </div>
                        </div>
                    </TabsContent>
                    <TabsContent value="json" class="mt-0 min-h-0 flex-1 overflow-y-auto p-4">
                        <JsonView :value="row" />
                    </TabsContent>
                </Tabs>

                <SheetFooter class="flex-row flex-wrap items-center border-t">
                    <slot v-if="row" name="actions" :row="row" />
                    <Button
                        v-if="!isInsert && !readonly && !usersTable"
                        type="button"
                        variant="destructive"
                        size="sm"
                        class="mr-auto"
                        @click="row && emit('delete', row)"
                    >
                        <Trash2 /> Delete row
                    </Button>
                    <Button type="button" variant="outline" class="ml-auto" @click="open = false">{{ readonly ? 'Close' : 'Cancel' }}</Button>
                    <Button v-if="!readonly" type="submit" :disabled="saving">
                        <Loader2 v-if="saving" class="animate-spin" /> {{ isInsert ? 'Insert row' : 'Save changes' }}
                    </Button>
                </SheetFooter>
            </form>
        </SheetContent>
    </Sheet>
</template>
