<script setup lang="ts">
import { router } from '@inertiajs/vue3';
import { Loader2 } from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import { toast } from 'vue-sonner';
import Field from '@/components/Field.vue';
import TypeBadge from '@/components/TypeBadge.vue';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import { useApi } from '@/composables/useApi';
import type { Table } from '@/types';

const props = defineProps<{ tables: Table[]; initialTable?: string | null }>();
const open = defineModel<boolean>('open', { required: true });

const tableName = ref('');
const columns = ref<string[]>([]);
const unique = ref(false);
const name = ref('');
const error = ref<string | null>(null);
const saving = ref(false);
const api = useApi();

const candidates = computed(() => props.tables.filter((t) => t.type !== 'view'));
const table = computed(() => candidates.value.find((t) => t.name === tableName.value));
const autoName = computed(() => (tableName.value && columns.value.length ? `${tableName.value}_${columns.value.join('_')}_idx` : 'table_column_idx'));

watch(open, (o) => {
    if (!o) return;
    tableName.value = props.initialTable ?? candidates.value[0]?.name ?? '';
    columns.value = [];
    unique.value = false;
    name.value = '';
    error.value = null;
});
watch(tableName, () => (columns.value = []));

function toggle(col: string, on: boolean | 'indeterminate') {
    columns.value = on === true ? [...columns.value, col] : columns.value.filter((c) => c !== col);
}

async function submit() {
    if (!tableName.value) {
        error.value = 'Pick a table.';
        return;
    }
    if (!columns.value.length) {
        error.value = 'Pick at least one column.';
        return;
    }
    saving.value = true;
    error.value = null;
    const res = await api.post<Table>(`/tables/${encodeURIComponent(tableName.value)}/indexes`, {
        name: name.value.trim() || undefined,
        columns: columns.value,
        unique: unique.value,
    });
    saving.value = false;
    if (res.error) {
        error.value = res.error.message;
        return;
    }
    toast.success(`Created index ${name.value.trim() || autoName.value}`);
    open.value = false;
    router.reload({ only: ['tables'] });
}
</script>

<template>
    <Dialog v-model:open="open">
        <DialogContent class="sm:max-w-lg">
            <form novalidate class="flex flex-col gap-4" @submit.prevent="submit">
                <DialogHeader>
                    <DialogTitle>Create index</DialogTitle>
                    <DialogDescription>
                        Indexes speed up filters, sorting and joins on the chosen columns. Column order matters: put the most selective
                        or most filtered column first.
                    </DialogDescription>
                </DialogHeader>
                <Field label="Table">
                    <Select v-model="tableName">
                        <SelectTrigger class="w-full font-mono text-xs" aria-label="Table"><SelectValue placeholder="Choose a table" /></SelectTrigger>
                        <SelectContent>
                            <SelectItem v-for="t in candidates" :key="t.name" :value="t.name" class="font-mono">{{ t.name }}</SelectItem>
                        </SelectContent>
                    </Select>
                </Field>
                <Field v-if="table" label="Columns" :hint="columns.length ? `Order: ${columns.join(', ')}` : 'Click columns in the order the index should use.'">
                    <div class="max-h-56 divide-y overflow-y-auto rounded-md border">
                        <label
                            v-for="c in table.columns"
                            :key="c.name"
                            class="flex cursor-pointer items-center gap-2.5 bg-surface-2 px-3 py-1.5 hover:bg-accent"
                        >
                            <Checkbox :model-value="columns.includes(c.name)" @update:model-value="toggle(c.name, $event)" />
                            <span class="font-mono text-xs">{{ c.name }}</span>
                            <TypeBadge :column="c" />
                            <span v-if="columns.includes(c.name)" class="ml-auto font-mono text-[10px] text-brand-text">#{{ columns.indexOf(c.name) + 1 }}</span>
                        </label>
                    </div>
                </Field>
                <Field label="Name" for="index-name" optional>
                    <Input id="index-name" v-model="name" :placeholder="autoName" class="font-mono" autocomplete="off" />
                </Field>
                <label class="flex items-center gap-2 text-sm">
                    <Switch v-model="unique" /> Unique
                    <span class="text-xs text-muted-foreground">Reject rows that duplicate these values.</span>
                </label>
                <p v-if="error" class="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive" role="alert">{{ error }}</p>
                <DialogFooter>
                    <Button type="button" variant="outline" @click="open = false">Cancel</Button>
                    <Button type="submit" :disabled="saving"><Loader2 v-if="saving" class="animate-spin" /> Create index</Button>
                </DialogFooter>
            </form>
        </DialogContent>
    </Dialog>
</template>
