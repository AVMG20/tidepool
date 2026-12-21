<script setup lang="ts">
import { router } from '@inertiajs/vue3';
import { Loader2 } from '@lucide/vue';
import { computed, reactive, ref, watch } from 'vue';
import { toast } from 'vue-sonner';
import Field from '@/components/Field.vue';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { useApi } from '@/composables/useApi';
import { cn } from '@/lib/utils';
import { KINDS, type Column, type ColumnDef, type Kind, type Table } from '@/types';
import { DEFAULT_PRESETS, KIND_INFO, ON_DELETE, friendlyDefault } from './editor';

const props = defineProps<{ table: Table; tables: Table[]; column: Column | null }>();
const open = defineModel<boolean>('open', { required: true });

const NONE = '__none__';
const form = reactive({
    name: '',
    type: 'text' as Kind,
    dimensions: 384,
    default: '',
    not_null: false,
    unique: false,
    refTable: NONE,
    refColumn: '',
    onDelete: 'NO ACTION',
});
const saving = ref(false);
const error = ref<string | null>(null);
const api = useApi();
const editing = computed(() => props.column !== null);

watch(
    open,
    (o) => {
        if (!o) return;
        const c = props.column;
        error.value = null;
        form.name = c?.name ?? '';
        form.type = c?.kind ?? 'text';
        form.dimensions = c?.dimensions || 384;
        form.default = friendlyDefault(c?.default) ?? '';
        form.not_null = c?.not_null ?? false;
        form.unique = c?.unique ?? false;
        form.refTable = c?.references?.table ?? NONE;
        form.refColumn = c?.references?.column ?? '';
        form.onDelete = c?.references?.on_delete?.toUpperCase() || 'NO ACTION';
    },
    { immediate: true },
);

const refTables = computed(() => props.tables.filter((t) => t.type !== 'view'));
const refColumns = computed(() => refTables.value.find((t) => t.name === form.refTable)?.columns ?? []);
watch(
    () => form.refTable,
    (t) => {
        if (t === NONE) return;
        if (!refColumns.value.some((c) => c.name === form.refColumn)) {
            form.refColumn = refColumns.value.find((c) => c.primary_key)?.name ?? refColumns.value[0]?.name ?? 'id';
        }
    },
);
const presets = computed(() => DEFAULT_PRESETS.filter((p) => !p.kinds || p.kinds.includes(form.type)));

function definition(): ColumnDef {
    return {
        name: form.name.trim(),
        type: form.type,
        dimensions: form.type === 'vector' ? Number(form.dimensions) : undefined,
        not_null: form.not_null,
        unique: form.unique,
        default: form.default.trim() ? form.default.trim() : null,
        references:
            form.refTable !== NONE
                ? { table: form.refTable, column: form.refColumn || 'id', on_delete: form.onDelete === 'NO ACTION' ? undefined : form.onDelete }
                : null,
    };
}

/** Only the fields that changed, so untouched defaults keep their exact SQL. */
function changes(c: Column, def: ColumnDef): Partial<ColumnDef> {
    const out: Partial<ColumnDef> = {};
    if (def.name !== c.name) out.name = def.name;
    if (def.type !== c.kind || (def.type === 'vector' && def.dimensions !== c.dimensions)) {
        out.type = def.type;
        if (def.type === 'vector') out.dimensions = def.dimensions;
    }
    if (def.not_null !== c.not_null) out.not_null = def.not_null;
    if (def.unique !== c.unique) out.unique = def.unique;
    if ((def.default ?? null) !== friendlyDefault(c.default)) out.default = def.default ?? null;
    const before = c.references ? `${c.references.table}.${c.references.column}.${(c.references.on_delete ?? '').toUpperCase()}` : '';
    const after = def.references ? `${def.references.table}.${def.references.column}.${(def.references.on_delete ?? '').toUpperCase()}` : '';
    if (before.replace(/NO ACTION$/, '') !== after.replace(/NO ACTION$/, '')) out.references = def.references ?? null;
    return out;
}

async function submit() {
    const def = definition();
    if (!/^[A-Za-z_][A-Za-z0-9_]{0,62}$/.test(def.name)) {
        error.value = 'Column names use letters, digits and underscores, starting with a letter or underscore.';
        return;
    }
    error.value = null;
    const base = `/tables/${encodeURIComponent(props.table.name)}/columns`;
    let res;
    if (props.column) {
        const body = changes(props.column, def);
        if (!Object.keys(body).length) {
            open.value = false;
            return;
        }
        saving.value = true;
        res = await api.patch<Table>(`${base}/${encodeURIComponent(props.column.name)}`, body);
    } else {
        saving.value = true;
        const body: ColumnDef = { ...def, default: def.default ?? undefined, references: def.references ?? undefined };
        res = await api.post<Table>(base, body);
    }
    saving.value = false;
    if (res.error) {
        error.value = res.error.message;
        return;
    }
    toast.success(props.column ? `Updated column ${def.name}` : `Added column ${def.name}`);
    open.value = false;
    router.reload({ only: ['tables', 'table'] });
}
</script>

<template>
    <Sheet v-model:open="open">
        <SheetContent class="w-full gap-0 sm:max-w-md">
            <form class="flex h-full flex-col" @submit.prevent="submit">
                <SheetHeader class="border-b">
                    <SheetTitle>{{ editing ? `Edit column ${column?.name}` : `Add column to ${table.name}` }}</SheetTitle>
                    <SheetDescription>
                        {{
                            editing
                                ? 'Changing the type or constraints rebuilds the table in a transaction; existing rows are copied over.'
                                : 'New columns are added to every existing row with their default (or NULL).'
                        }}
                    </SheetDescription>
                </SheetHeader>

                <div class="flex flex-1 flex-col gap-5 overflow-y-auto p-4">
                    <Field label="Name" for="col-name">
                        <Input id="col-name" v-model="form.name" autofocus autocomplete="off" class="font-mono" placeholder="column_name" />
                    </Field>

                    <Field label="Type" :hint="KIND_INFO[form.type]">
                        <div class="grid grid-cols-3 gap-1.5" role="radiogroup" aria-label="Column type">
                            <button
                                v-for="k in KINDS"
                                :key="k"
                                type="button"
                                role="radio"
                                :aria-checked="form.type === k"
                                :class="
                                    cn(
                                        'h-8 rounded-md border bg-surface-2 font-mono text-xs text-muted-foreground hover:bg-accent hover:text-foreground',
                                        form.type === k && 'border-brand/60 bg-brand/10 text-brand-text',
                                    )
                                "
                                @click="form.type = k"
                            >
                                {{ k }}
                            </button>
                        </div>
                    </Field>

                    <Field v-if="form.type === 'vector'" label="Dimensions" for="col-dims" hint="Must match your embedding model, e.g. 384, 768, 1536.">
                        <Input id="col-dims" v-model.number="form.dimensions" type="number" min="1" max="65536" class="font-mono" />
                    </Field>

                    <Field label="Default value" for="col-default" optional hint="now() and uuid() are evaluated per row. Wrap raw SQL in parentheses.">
                        <Input id="col-default" v-model="form.default" class="font-mono" placeholder="NULL" autocomplete="off" />
                        <div class="flex flex-wrap gap-1">
                            <button
                                v-for="p in presets"
                                :key="p.value"
                                type="button"
                                class="rounded border bg-surface-2 px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground hover:bg-accent hover:text-foreground"
                                @click="form.default = p.value === 'null' ? '' : p.value"
                            >
                                {{ p.label }}
                            </button>
                        </div>
                    </Field>

                    <fieldset class="flex flex-col gap-2">
                        <legend class="mb-1 text-xs font-medium text-muted-foreground">Constraints</legend>
                        <label class="flex items-start gap-2.5 rounded-md border bg-surface-2 px-3 py-2">
                            <Checkbox v-model="form.not_null" class="mt-0.5" />
                            <span class="flex flex-col">
                                <span class="text-sm">Not null</span>
                                <span class="text-xs text-muted-foreground">Every row must have a value.</span>
                            </span>
                        </label>
                        <label class="flex items-start gap-2.5 rounded-md border bg-surface-2 px-3 py-2">
                            <Checkbox v-model="form.unique" class="mt-0.5" />
                            <span class="flex flex-col">
                                <span class="text-sm">Unique</span>
                                <span class="text-xs text-muted-foreground">No two rows may share a value.</span>
                            </span>
                        </label>
                        <p v-if="column?.primary_key" class="text-xs text-muted-foreground">
                            This column is the primary key. Primary keys are chosen when a table is created.
                        </p>
                    </fieldset>

                    <fieldset class="flex flex-col gap-2">
                        <legend class="mb-1 text-xs font-medium text-muted-foreground">Foreign key</legend>
                        <div class="grid grid-cols-2 gap-2">
                            <Select v-model="form.refTable">
                                <SelectTrigger class="w-full font-mono text-xs" aria-label="Referenced table"><SelectValue /></SelectTrigger>
                                <SelectContent>
                                    <SelectItem :value="NONE">No reference</SelectItem>
                                    <SelectItem v-for="t in refTables" :key="t.name" :value="t.name" class="font-mono">{{ t.name }}</SelectItem>
                                </SelectContent>
                            </Select>
                            <Select v-model="form.refColumn" :disabled="form.refTable === NONE">
                                <SelectTrigger class="w-full font-mono text-xs" aria-label="Referenced column"><SelectValue placeholder="column" /></SelectTrigger>
                                <SelectContent>
                                    <SelectItem v-for="c in refColumns" :key="c.name" :value="c.name" class="font-mono">{{ c.name }}</SelectItem>
                                </SelectContent>
                            </Select>
                        </div>
                        <Select v-if="form.refTable !== NONE" v-model="form.onDelete">
                            <SelectTrigger class="w-full text-xs" aria-label="On delete"><SelectValue /></SelectTrigger>
                            <SelectContent>
                                <SelectItem v-for="o in ON_DELETE" :key="o" :value="o">On delete: {{ o.toLowerCase() }}</SelectItem>
                            </SelectContent>
                        </Select>
                    </fieldset>

                    <p v-if="error" class="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive" role="alert">
                        {{ error }}
                    </p>
                </div>

                <SheetFooter class="flex-row justify-end border-t">
                    <Button type="button" variant="outline" @click="open = false">Cancel</Button>
                    <Button type="submit" :disabled="saving || !form.name"><Loader2 v-if="saving" class="animate-spin" /> {{ editing ? 'Save column' : 'Add column' }}</Button>
                </SheetFooter>
            </form>
        </SheetContent>
    </Sheet>
</template>
