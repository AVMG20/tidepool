<script setup lang="ts">
import { router } from '@inertiajs/vue3';
import { EyeOff, Loader2, Lock, UserRound } from '@lucide/vue';
import RulesEditor from './RulesEditor.vue';
import { computed, reactive, ref, watch } from 'vue';
import { toast } from 'vue-sonner';
import Field from '@/components/Field.vue';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Input } from '@/components/ui/input';
import { Switch } from '@/components/ui/switch';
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
    hidden: false,
    read_only: false,
    owner: false,
    rules: [] as string[],
});
const saving = ref(false);
const error = ref<string | null>(null);
const rulesEditor = ref<InstanceType<typeof RulesEditor> | null>(null);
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
        form.default = friendlyDefault(c?.default, c?.auto) ?? '';
        form.not_null = c?.not_null ?? false;
        form.unique = c?.unique ?? false;
        form.refTable = c?.references?.table ?? NONE;
        form.refColumn = c?.references?.column ?? '';
        form.onDelete = c?.references?.on_delete?.toUpperCase() || 'NO ACTION';
        form.hidden = c?.hidden ?? false;
        form.read_only = c?.read_only ?? false;
        form.owner = c?.owner ?? false;
        form.rules = [...(c?.rules ?? [])];
    },
    { immediate: true },
);

/** Another column that is already the table's owner (a table has one). */
const otherOwner = computed(() => props.table.columns.find((c) => c.owner && c.name !== props.column?.name)?.name ?? null);
const ownerAllowed = computed(() => form.type === 'text' || form.type === 'uuid');
const ownerHint = computed(() => {
    if (otherOwner.value) return `${otherOwner.value} is already this table's owner column.`;
    if (!ownerAllowed.value) return 'Only text and uuid columns can hold end user ids.';
    return "Set to the signed-in user on insert. Clients only read, change and get realtime updates of their own rows; they can't set it.";
});
watch(ownerAllowed, (ok) => {
    if (!ok) form.owner = false;
});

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
// A new foreign key column takes the type of the column it points at (uuid ids need uuid columns).
watch(
    () => [form.refTable, form.refColumn],
    () => {
        const target = refColumns.value.find((c) => c.name === form.refColumn);
        if (!editing.value && target && target.kind !== 'vector') form.type = target.kind;
    },
);
const presets = computed(() => DEFAULT_PRESETS.filter((p) => !p.kinds || p.kinds.includes(form.type)));
const defaultHint = computed(
    () =>
        DEFAULT_PRESETS.find((p) => p.value === form.default.trim())?.hint ??
        'now() and uuid() are evaluated per row. Wrap raw SQL in parentheses.',
);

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
        hidden: form.hidden,
        read_only: form.read_only,
        owner: form.owner,
        rules: [...form.rules],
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
    if ((def.default ?? null) !== friendlyDefault(c.default, c.auto)) out.default = def.default ?? null;
    const before = c.references ? `${c.references.table}.${c.references.column}.${(c.references.on_delete ?? '').toUpperCase()}` : '';
    const after = def.references ? `${def.references.table}.${def.references.column}.${(def.references.on_delete ?? '').toUpperCase()}` : '';
    if (before.replace(/NO ACTION$/, '') !== after.replace(/NO ACTION$/, '')) out.references = def.references ?? null;
    return out;
}

/** Access flags and rules that changed. They are sent on their own so the table isn't rebuilt. */
function flagChanges(c: Column, def: ColumnDef): Pick<ColumnDef, 'hidden' | 'read_only' | 'owner' | 'rules'> {
    const out: Pick<ColumnDef, 'hidden' | 'read_only' | 'owner' | 'rules'> = {};
    if (!!def.hidden !== !!c.hidden) out.hidden = !!def.hidden;
    if (!!def.read_only !== !!c.read_only) out.read_only = !!def.read_only;
    if (!!def.owner !== !!c.owner) out.owner = !!def.owner;
    if (JSON.stringify(def.rules ?? []) !== JSON.stringify(c.rules ?? [])) out.rules = def.rules ?? [];
    return out;
}

async function submit() {
    const pendingError = rulesEditor.value?.commitPending() ?? null;
    if (pendingError) {
        error.value = pendingError;
        return;
    }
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
        const flags = flagChanges(props.column, def);
        if (!Object.keys(body).length && !Object.keys(flags).length) {
            toast.info('No changes to save');
            open.value = false;
            return;
        }
        saving.value = true;
        let name = props.column.name;
        // Rules and access flags go in their own PATCHes, which never rebuild the table. A column
        // stops being the owner first, so its type can then change to one an owner can't have.
        const { rules, ...access } = flags;
        const accessFirst = access.owner === false;
        if (accessFirst) res = await api.patch<Table>(`${base}/${encodeURIComponent(name)}`, access);
        if (!res?.error && Object.keys(body).length) {
            res = await api.patch<Table>(`${base}/${encodeURIComponent(name)}`, body);
            if (!res.error && body.name) name = body.name;
        }
        if (!accessFirst && !res?.error && Object.keys(access).length) {
            res = await api.patch<Table>(`${base}/${encodeURIComponent(name)}`, access);
        }
        if (!res?.error && rules) {
            res = await api.patch<Table>(`${base}/${encodeURIComponent(name)}`, { rules });
        }
    } else {
        saving.value = true;
        const body: ColumnDef = {
            ...def,
            default: def.default ?? undefined,
            references: def.references ?? undefined,
            hidden: def.hidden || undefined,
            read_only: def.read_only || undefined,
            owner: def.owner || undefined,
            rules: def.rules?.length ? def.rules : undefined,
        };
        res = await api.post<Table>(base, body);
    }
    saving.value = false;
    if (!res) return;
    if (res.error) {
        error.value = res.error.message;
        return;
    }
    toast.success(props.column ? 'Column updated' : `Added column ${def.name}`, { description: props.column ? def.name : undefined });
    open.value = false;
    router.reload({ only: ['tables', 'table'] });
}
</script>

<template>
    <Sheet v-model:open="open">
        <SheetContent class="w-full gap-0 sm:max-w-md">
            <form novalidate class="flex h-full flex-col" @submit.prevent="submit">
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

                    <Field label="Default value" for="col-default" optional :hint="defaultHint">
                        <Input id="col-default" v-model="form.default" class="font-mono" placeholder="None (NULL)" autocomplete="off" />
                        <div class="flex flex-wrap gap-1" role="group" aria-label="Default presets">
                            <button
                                v-for="p in presets"
                                :key="p.value"
                                type="button"
                                :title="p.hint"
                                :aria-pressed="form.default === (p.value === 'null' ? '' : p.value)"
                                :class="
                                    cn(
                                        'rounded border bg-surface-2 px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground hover:bg-accent hover:text-foreground',
                                        form.default === (p.value === 'null' ? '' : p.value) && 'border-brand/50 bg-brand/10 text-brand-text',
                                    )
                                "
                                @click="form.default = p.value === 'null' ? '' : p.value"
                            >
                                {{ p.value === 'null' ? 'none' : p.label }}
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

                    <fieldset class="flex flex-col gap-2">
                        <legend class="mb-1 text-xs font-medium text-muted-foreground">API access</legend>
                        <label for="col-hidden" class="flex items-start gap-3 rounded-md border bg-surface-2 px-3 py-2">
                            <EyeOff class="mt-0.5 size-4 shrink-0 text-muted-foreground" />
                            <span class="flex flex-1 flex-col">
                                <span class="text-sm">Hidden from clients</span>
                                <span class="text-xs text-muted-foreground">
                                    Only the service role, the dashboard and hooks can read it. Anon keys and signed-in users never see it.
                                </span>
                            </span>
                            <Switch id="col-hidden" v-model="form.hidden" class="mt-0.5" />
                        </label>
                        <label for="col-read-only" class="flex items-start gap-3 rounded-md border bg-surface-2 px-3 py-2">
                            <Lock class="mt-0.5 size-4 shrink-0 text-muted-foreground" />
                            <span class="flex flex-1 flex-col">
                                <span class="text-sm">Read-only for clients</span>
                                <span class="text-xs text-muted-foreground">
                                    Only hooks and the service role can set it, for example a before_insert hook that fills it in.
                                </span>
                            </span>
                            <Switch id="col-read-only" v-model="form.read_only" class="mt-0.5" />
                        </label>
                        <label
                            for="col-owner"
                            :class="[
                                'flex items-start gap-3 rounded-md border bg-surface-2 px-3 py-2',
                                (otherOwner || !ownerAllowed) && !form.owner && 'opacity-60',
                            ]"
                        >
                            <UserRound class="mt-0.5 size-4 shrink-0 text-muted-foreground" />
                            <span class="flex flex-1 flex-col">
                                <span class="text-sm">Owner</span>
                                <span class="text-xs text-muted-foreground">{{ ownerHint }}</span>
                            </span>
                            <Switch
                                id="col-owner"
                                v-model="form.owner"
                                class="mt-0.5"
                                :disabled="(!!otherOwner || !ownerAllowed) && !form.owner"
                            />
                        </label>
                        <p v-if="editing" class="text-xs text-muted-foreground">Changing only these switches doesn't rebuild the table.</p>
                    </fieldset>

                    <fieldset class="flex min-w-0 flex-col gap-2">
                        <legend class="mb-1 text-xs font-medium text-muted-foreground">Validation</legend>
                        <p class="-mt-1 text-xs text-muted-foreground">
                            Laravel-style rules, checked on every insert and update from REST, MCP and functions, after before hooks. Raw SQL skips them.
                        </p>
                        <RulesEditor ref="rulesEditor" v-model="form.rules" :kind="form.type" :tables="refTables" />
                    </fieldset>

                    <p v-if="error" class="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive" role="alert">
                        {{ error }}
                    </p>
                </div>

                <SheetFooter class="flex-row justify-end border-t">
                    <Button type="button" variant="outline" @click="open = false">Cancel</Button>
                    <Button type="submit" :disabled="saving"><Loader2 v-if="saving" class="animate-spin" /> {{ editing ? 'Save column' : 'Add column' }}</Button>
                </SheetFooter>
            </form>
        </SheetContent>
    </Sheet>
</template>
