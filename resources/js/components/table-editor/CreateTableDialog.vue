<script setup lang="ts">
import { router, usePage } from '@inertiajs/vue3';
import { Info, Loader2, Plus, Trash2 } from '@lucide/vue';
import { computed, reactive, ref, watch } from 'vue';
import { toast } from 'vue-sonner';
import Field from '@/components/Field.vue';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { useApi } from '@/composables/useApi';
import { KINDS, type ColumnDef, type Kind, type ProjectProps, type Table } from '@/types';
import { KIND_INFO, nextId } from './editor';

const props = defineProps<{ tables: Table[] }>();
const open = defineModel<boolean>('open', { required: true });

interface Row {
    id: number;
    name: string;
    type: Kind;
    dimensions: number;
    default: string;
    not_null: boolean;
    unique: boolean;
    primary_key: boolean;
    references: string;
}

const blank = (over: Partial<Row> = {}): Row => ({
    id: nextId(),
    name: '',
    type: 'text',
    dimensions: 384,
    default: '',
    not_null: false,
    unique: false,
    primary_key: false,
    references: '',
    ...over,
});

const form = reactive({ name: '', timestamps: true, idType: 'integer' as 'integer' | 'uuid', columns: [] as Row[] });
const saving = ref(false);
const error = ref<string | null>(null);
const api = useApi();
const page = usePage<ProjectProps>();

function reset() {
    form.name = '';
    form.timestamps = true;
    form.idType = 'integer';
    addedKeyRow = null;
    form.columns = [blank({ name: 'title' })];
    error.value = null;
}
watch(open, (o) => o && reset(), { immediate: true });

type KeyMode = 'integer' | 'uuid' | 'custom';
const KEY_MODES: KeyMode[] = ['integer', 'uuid', 'custom'];

const hasPk = computed(() => form.columns.some((c) => c.primary_key));
// Ticking PK on any column means a custom key; otherwise Tidepool adds the id.
const keyMode = computed<KeyMode>(() => (hasPk.value ? 'custom' : form.idType));
// The row "custom" added, so switching back can take it out again.
let addedKeyRow: number | null = null;

function chooseKey(mode: KeyMode) {
    if (mode === 'custom') {
        if (hasPk.value) return;
        const id = form.columns.find((c) => c.name.trim() === 'id');
        if (id) {
            id.primary_key = true;
        } else {
            const row = blank({ name: 'id', type: 'text', primary_key: true });
            addedKeyRow = row.id;
            form.columns.unshift(row);
        }
        return;
    }
    form.idType = mode;
    form.columns.forEach((c) => (c.primary_key = false));
    form.columns = form.columns.filter((c) => !(c.id === addedKeyRow && c.name.trim() === 'id' && !c.default.trim()));
    addedKeyRow = null;
}
const refTargets = computed(() =>
    props.tables
        .filter((t) => t.type !== 'view')
        .flatMap((t) => t.columns.filter((c) => c.primary_key || c.unique).map((c) => `${t.name}.${c.name}`)),
);
// A foreign key column takes the type of the column it points at (uuid ids need uuid columns).
function matchReferenceType(c: Row) {
    if (!c.references || c.references === '__none__') return;
    const [table, column] = c.references.split('.');
    const target = props.tables.find((t) => t.name === table)?.columns.find((col) => col.name === column);
    if (target && target.kind !== 'vector') c.type = target.kind;
}

const nameValid = computed(() => /^[A-Za-z_][A-Za-z0-9_]{0,62}$/.test(form.name));

async function submit() {
    if (!nameValid.value) {
        error.value = 'Use letters, digits and underscores, starting with a letter or underscore.';
        return;
    }
    const columns: ColumnDef[] = form.columns
        .filter((c) => c.name.trim())
        .map((c) => {
            const [table, column] = c.references && c.references !== '__none__' ? c.references.split('.') : [];
            return {
                name: c.name.trim(),
                type: c.type,
                dimensions: c.type === 'vector' ? Number(c.dimensions) : undefined,
                default: c.default.trim() ? c.default.trim() : undefined,
                not_null: c.not_null || undefined,
                unique: c.unique || undefined,
                primary_key: c.primary_key || undefined,
                references: table ? { table, column: column ?? 'id' } : undefined,
            };
        });
    saving.value = true;
    error.value = null;
    const res = await api.post<Table>('/tables', {
        name: form.name,
        columns,
        timestamps: form.timestamps,
        id_type: hasPk.value ? undefined : form.idType,
    });
    saving.value = false;
    if (res.error) {
        error.value = res.error.message;
        return;
    }
    toast.success(`Created table ${form.name}`);
    open.value = false;
    router.visit(`/project/${page.props.project.ref}/editor/${encodeURIComponent(form.name)}`);
}
</script>

<template>
    <Dialog v-model:open="open">
        <DialogContent class="max-h-[90vh] overflow-y-auto sm:max-w-4xl">
            <form novalidate class="flex flex-col gap-5" @submit.prevent="submit">
                <DialogHeader>
                    <DialogTitle>Create a new table</DialogTitle>
                    <DialogDescription>
                        Every table gets REST endpoints, realtime changes and MCP tools as soon as it exists.
                    </DialogDescription>
                </DialogHeader>

                <div class="grid gap-4 sm:grid-cols-[1fr_auto] sm:items-end">
                    <Field label="Name" for="new-table-name" hint="Lowercase snake_case reads best in URLs: /rest/v1/…/blog_posts">
                        <Input id="new-table-name" v-model="form.name" autofocus placeholder="todos" class="font-mono" autocomplete="off" />
                    </Field>
                    <label class="flex items-start gap-2 text-sm sm:mb-5">
                        <Switch v-model="form.timestamps" class="mt-0.5" />
                        <span class="flex flex-col">
                            <span class="text-foreground">Timestamps</span>
                            <span class="text-xs text-muted-foreground">
                                Adds <code class="font-mono">created_at</code> and <code class="font-mono">updated_at</code>, kept up to date for you
                            </span>
                        </span>
                    </label>
                </div>

                <div class="flex flex-col gap-2">
                    <div class="flex items-center justify-between">
                        <span class="text-xs font-medium text-muted-foreground">Columns</span>
                        <div class="flex items-center gap-2 text-xs text-muted-foreground">
                            <span class="hidden sm:inline">Primary key:</span>
                            <div role="radiogroup" aria-label="Primary key" class="flex rounded-md border p-0.5">
                                <button
                                    v-for="m in KEY_MODES"
                                    :key="m"
                                    type="button"
                                    role="radio"
                                    :aria-checked="keyMode === m"
                                    class="rounded-[5px] px-2 py-0.5 font-mono transition-colors"
                                    :class="keyMode === m ? 'bg-accent text-foreground' : 'hover:text-foreground'"
                                    @click="chooseKey(m)"
                                >
                                    {{ m }}
                                </button>
                            </div>
                            <Tooltip>
                                <TooltipTrigger as-child>
                                    <Info class="size-3.5" aria-label="About primary keys" tabindex="0" />
                                </TooltipTrigger>
                                <TooltipContent class="max-w-72">
                                    <p><b>integer</b>: adds <code>id</code> as 1, 2, 3… Short and fast.</p>
                                    <p class="mt-1">
                                        <b>uuid</b>: adds <code>id</code> as a time-ordered UUIDv7 made on insert. Not guessable, and clients or
                                        other systems can make ids themselves.
                                    </p>
                                    <p class="mt-1"><b>custom</b>: you pick the key. Tick PK on your own column(s), with any type, default and rules.</p>
                                </TooltipContent>
                            </Tooltip>
                        </div>
                    </div>
                    <div class="overflow-x-auto rounded-md border">
                        <table class="w-full min-w-[760px] text-xs">
                            <thead class="bg-surface-2 text-muted-foreground">
                                <tr class="[&>th]:px-2 [&>th]:py-1.5 [&>th]:text-left [&>th]:font-medium">
                                    <th class="w-[22%]">Name</th>
                                    <th class="w-[20%]">Type</th>
                                    <th class="w-[18%]">Default</th>
                                    <th class="w-[20%]">References</th>
                                    <th class="text-center">PK</th>
                                    <th class="text-center" title="Every row must have a value">Not null</th>
                                    <th class="text-center">Unique</th>
                                    <th class="w-8"><span class="sr-only">Remove</span></th>
                                </tr>
                            </thead>
                            <tbody>
                                <tr v-for="(c, i) in form.columns" :key="c.id" class="border-t [&>td]:px-2 [&>td]:py-1.5">
                                    <td>
                                        <Input v-model="c.name" :aria-label="`Column ${i + 1} name`" placeholder="column_name" class="h-7 font-mono text-xs" />
                                    </td>
                                    <td>
                                        <div class="flex gap-1">
                                            <Select v-model="c.type">
                                                <SelectTrigger size="sm" class="w-full font-mono text-xs" :aria-label="`Column ${i + 1} type`">
                                                    <SelectValue>{{ c.type }}</SelectValue>
                                                </SelectTrigger>
                                                <SelectContent>
                                                    <SelectItem v-for="k in KINDS" :key="k" :value="k">
                                                        <span class="font-mono">{{ k }}</span>
                                                        <span class="ml-2 text-muted-foreground">{{ KIND_INFO[k] }}</span>
                                                    </SelectItem>
                                                </SelectContent>
                                            </Select>
                                            <Input
                                                v-if="c.type === 'vector'"
                                                v-model.number="c.dimensions"
                                                type="number"
                                                min="1"
                                                max="65536"
                                                aria-label="Dimensions"
                                                class="h-7 w-20 font-mono text-xs"
                                            />
                                        </div>
                                    </td>
                                    <td>
                                        <Input
                                            v-model="c.default"
                                            :list="`defaults-${c.id}`"
                                            :aria-label="`Column ${i + 1} default`"
                                            placeholder="NULL"
                                            class="h-7 font-mono text-xs"
                                        />
                                        <datalist :id="`defaults-${c.id}`">
                                            <option value="now()" />
                                            <option value="uuid()" />
                                            <option value="true" />
                                            <option value="false" />
                                            <option value="0" />
                                        </datalist>
                                    </td>
                                    <td>
                                        <Select v-model="c.references" @update:model-value="matchReferenceType(c)">
                                            <SelectTrigger size="sm" class="w-full font-mono text-xs" :aria-label="`Column ${i + 1} references`">
                                                <SelectValue placeholder="—" />
                                            </SelectTrigger>
                                            <SelectContent>
                                                <SelectItem value="__none__">No reference</SelectItem>
                                                <SelectItem v-for="t in refTargets" :key="t" :value="t" class="font-mono">{{ t }}</SelectItem>
                                            </SelectContent>
                                        </Select>
                                    </td>
                                    <td class="text-center"><Checkbox v-model="c.primary_key" :aria-label="`Column ${i + 1} primary key`" /></td>
                                    <td class="text-center"><Checkbox v-model="c.not_null" :aria-label="`Column ${i + 1} not null`" /></td>
                                    <td class="text-center"><Checkbox v-model="c.unique" :aria-label="`Column ${i + 1} unique`" /></td>
                                    <td>
                                        <Tooltip>
                                            <TooltipTrigger as-child>
                                                <Button type="button" variant="ghost" size="icon-xs" :aria-label="`Remove column ${i + 1}`" @click="form.columns.splice(i, 1)">
                                                    <Trash2 />
                                                </Button>
                                            </TooltipTrigger>
                                            <TooltipContent>Remove</TooltipContent>
                                        </Tooltip>
                                    </td>
                                </tr>
                                <tr v-if="!form.columns.length" class="border-t">
                                    <td colspan="8" class="px-3 py-4 text-center text-muted-foreground">No columns yet. The table will only have an id.</td>
                                </tr>
                            </tbody>
                        </table>
                    </div>
                    <Button type="button" variant="outline" size="sm" class="self-start" @click="form.columns.push(blank())">
                        <Plus /> Add column
                    </Button>
                </div>

                <p v-if="error" class="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive" role="alert">
                    {{ error }}
                </p>

                <DialogFooter>
                    <Button type="button" variant="outline" @click="open = false">Cancel</Button>
                    <Button type="submit" :disabled="saving">
                        <Loader2 v-if="saving" class="animate-spin" /> Create table
                    </Button>
                </DialogFooter>
            </form>
        </DialogContent>
    </Dialog>
</template>
