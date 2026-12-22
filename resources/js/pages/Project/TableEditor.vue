<script setup lang="ts">
import { router, usePage } from '@inertiajs/vue3';
import {
    BookOpen,
    Bot,
    ChevronLeft,
    ChevronRight,
    Code2,
    Copy,
    Eye,
    Lock,
    LogOut,
    MoreHorizontal,
    Plus,
    RefreshCw,
    Rows3,
    Table2,
    TextCursorInput,
    Sparkles,
    Trash2,
    UserPlus,
    UsersRound,
    Zap,
} from '@lucide/vue';
import type { QueryBuilder } from '@tidepool/js';
import { computed, onMounted, ref, shallowRef, watch } from 'vue';
import { toast } from 'vue-sonner';
import CodeBlock from '@/components/CodeBlock.vue';
import EmptyState from '@/components/EmptyState.vue';
import HooksPanel from '@/components/hooks/HooksPanel.vue';
import { useHooks } from '@/components/hooks/useHooks';
import AddUserDialog from '@/components/table-editor/AddUserDialog.vue';
import ColumnSheet from '@/components/table-editor/ColumnSheet.vue';
import CreateTableDialog from '@/components/table-editor/CreateTableDialog.vue';
import FilterPopover from '@/components/table-editor/FilterPopover.vue';
import RenameDialog from '@/components/table-editor/RenameDialog.vue';
import RowSheet from '@/components/table-editor/RowSheet.vue';
import RowsGrid from '@/components/table-editor/RowsGrid.vue';
import SortPopover from '@/components/table-editor/SortPopover.vue';
import TableList from '@/components/table-editor/TableList.vue';
import {
    COMMON_USER_FIELDS,
    filtersFrom,
    isEditable,
    isUsersTable,
    primaryKey,
    type FilterRule,
    type RowData,
    type SortRule,
    type UserRef,
    userOf,
} from '@/components/table-editor/editor';
import { useUserActions } from '@/components/table-editor/useUserActions';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { useApi } from '@/composables/useApi';
import { useConfirm } from '@/composables/useConfirm';
import { useCopy } from '@/composables/useCopy';
import { useTidepool } from '@/composables/useTidepool';
import ProjectLayout from '@/layouts/ProjectLayout.vue';
import { formatNumber, pluralize } from '@/lib/format';
import { cn } from '@/lib/utils';
import type { Column, ProjectProps, Table } from '@/types';

const props = defineProps<{ tables: Table[]; system_tables: Table[]; table: Table | null }>();

const page = usePage<ProjectProps>();
const ref_ = computed(() => page.props.project.ref);
const tp = useTidepool();
const api = useApi();
const confirm = useConfirm();
const { copy } = useCopy();

const rows = shallowRef<RowData[]>([]);
const total = ref<number | null>(null);
const loading = ref(false);
const loadError = ref<string | null>(null);
const pageIndex = ref(0);
const pageSize = ref(100);
const filters = ref<FilterRule[]>(filtersFrom(page.url, props.table));
const sorts = ref<SortRule[]>([]);
const selected = ref(new Set<string>());

const createOpen = ref(false);
const columnOpen = ref(false);
const editingColumn = ref<Column | null>(null);
const rowOpen = ref(false);
const openRow = ref<RowData | null>(null);
const renameTableOpen = ref(false);
const renameColumnOpen = ref(false);
const renamingColumn = ref<Column | null>(null);
const definitionOpen = ref(false);

const table = computed(() => props.table);
const pk = computed(() => (table.value ? primaryKey(table.value) : []));
const editable = computed(() => !!table.value && isEditable(table.value));
const schemaEditable = computed(() => !!table.value && table.value.type !== 'view' && !isSystem.value);
// Tidepool's own tables: read-only, with their secrets masked.
const isSystem = computed(() => !!table.value?.system);
const queryable = computed(() => table.value?.columns.filter((c) => !c.secret) ?? []);
const isView = computed(() => table.value?.type === 'view');
// The users table's rows come and go with end users: adding or deleting one
// adds or deletes the user. Its columns are edited like any other table's.
const usersTable = computed(() => !!table.value && isUsersTable(table.value));
const listsUsers = computed(() => usersTable.value || table.value?.name === '_tp_users');
const listsSessions = computed(() => table.value?.name === '_tp_sessions');
const addUserOpen = ref(false);
const users = useUserActions();
const missingUserFields = computed(() =>
    COMMON_USER_FIELDS.filter((f) => !table.value?.columns.some((c) => c.name === f.name)),
);
const addingFields = ref(false);
const pageCount = computed(() => (total.value === null ? null : Math.max(1, Math.ceil(total.value / pageSize.value))));
const from = computed(() => (rows.value.length ? pageIndex.value * pageSize.value + 1 : 0));

// ---- Data | Hooks view (kept in ?view=hooks) -------------------------------
type View = 'data' | 'hooks';
function viewFrom(url: string): View {
    const query = url.split('?')[1] ?? '';
    return new URLSearchParams(query).get('view') === 'hooks' ? 'hooks' : 'data';
}
const wantedView = ref<View>(viewFrom(page.url));
const view = computed<View>(() => (isSystem.value ? 'data' : wantedView.value));
const hooks = useHooks();
const hookCount = computed(() => (table.value ? hooks.countFor(table.value.name) : 0));
onMounted(() => {
    // Support /editor?table=name as well as /editor/name.
    const wanted = new URLSearchParams(window.location.search).get('table');
    if (wanted && props.table?.name !== wanted && props.tables.some((t) => t.name === wanted)) {
        const rest = new URLSearchParams(window.location.search);
        rest.delete('table');
        const qs = rest.toString();
        router.visit(`/project/${ref_.value}/editor/${encodeURIComponent(wanted)}${qs ? `?${qs}` : ''}`, { replace: true });
        return;
    }
    void hooks.refresh();
});

function setView(next: View) {
    wantedView.value = next;
    const url = new URL(window.location.href);
    if (next === 'hooks') url.searchParams.set('view', 'hooks');
    else url.searchParams.delete('view');
    window.history.replaceState(window.history.state, '', url.pathname + url.search + url.hash);
}
const to = computed(() => pageIndex.value * pageSize.value + rows.value.length);

function rowKey(row: RowData, index: number): string {
    if (!pk.value.length) return `#${index}`;
    return JSON.stringify(pk.value.map((k) => row[k]));
}

let controller: AbortController | null = null;

function applyFilters<T>(q: QueryBuilder<T>): QueryBuilder<T> {
    for (const f of filters.value) {
        const v = f.value.trim();
        switch (f.op) {
            case 'is':
                q.is(f.column, v.toLowerCase() === 'true' ? true : v.toLowerCase() === 'false' ? false : null);
                break;
            case 'in':
                q.in(
                    f.column,
                    v
                        .split(',')
                        .map((s) => s.trim())
                        .filter(Boolean),
                );
                break;
            case 'like':
                q.like(f.column, v);
                break;
            case 'ilike':
                q.ilike(f.column, v);
                break;
            default:
                q.match(f.column, f.op, v);
        }
    }
    return q;
}

async function load() {
    const t = table.value;
    if (!t) return;
    controller?.abort();
    const current = (controller = new AbortController());
    loading.value = true;
    loadError.value = null;

    const q = applyFilters(tp.from(t.name).select('*', { count: 'exact' }));
    const order = sorts.value.length ? sorts.value : pk.value.map((column) => ({ column, ascending: true }));
    for (const s of order) q.order(s.column, { ascending: s.ascending });
    q.range(pageIndex.value * pageSize.value, (pageIndex.value + 1) * pageSize.value - 1).abortSignal(current.signal);

    const res = await q;
    if (current.signal.aborted) return;
    loading.value = false;
    if (res.error) {
        loadError.value = res.error.message;
        rows.value = [];
        total.value = null;
        return;
    }
    if (!res.data.length && res.count && pageIndex.value > 0) {
        // The last page is gone, such as after deleting all of its rows.
        pageIndex.value = Math.min(pageIndex.value, Math.ceil(res.count / pageSize.value)) - 1;
        return;
    }
    rows.value = res.data;
    total.value = res.count;
    selected.value = new Set();
}

watch(
    () => table.value?.name,
    (_, before) => {
        if (before === undefined) return load();
        const linked = filtersFrom(page.url, table.value);
        rows.value = [];
        total.value = null;
        selected.value = new Set();
        const reset = pageIndex.value !== 0 || filters.value.length + linked.length > 0 || sorts.value.length > 0;
        pageIndex.value = 0;
        if (filters.value.length + linked.length) filters.value = linked;
        if (sorts.value.length) sorts.value = [];
        if (!reset) load();
    },
    { immediate: true },
);
watch([filters, sorts, pageSize], () => {
    pageIndex.value = 0;
    load();
});
watch(pageIndex, load);
// Columns can change under us (edit column, add column): refetch rows.
watch(
    () => table.value?.columns.map((c) => `${c.name}:${c.type}`).join(','),
    (now, before) => {
        if (before !== undefined && now !== before) load();
    },
);

function match(q: QueryBuilder<RowData[]>, row: RowData) {
    for (const k of pk.value) q.eq(k, row[k]);
    return q;
}

type RowDone = (ok: boolean, fields?: Record<string, string[]>) => void;

async function saveCell(row: RowData, column: Column, value: unknown, done: (ok: boolean, error?: string) => void) {
    const t = table.value!;
    const res = await match(tp.from(t.name).update({ [column.name]: value }), row);
    if (res.error) {
        // Validation errors for this cell show inline; anything else is a toast.
        const own = res.error.fields?.[column.name];
        if (own?.length) return done(false, own.join(' '));
        toast.error(`Could not update ${column.name}`, { description: res.error.message });
        return done(false);
    }
    const updated = res.data[0];
    if (!updated) {
        toast.error('The row no longer exists', { description: 'Someone may have deleted it. Refreshing.' });
        load();
        return done(false);
    }
    rows.value = rows.value.map((r) => (r === row ? updated : r));
    done(true);
}

async function updateRow(row: RowData, values: RowData, done: RowDone) {
    const t = table.value!;
    const res = await match(tp.from(t.name).update(values), row);
    if (res.error) {
        if (res.error.fields) return done(false, res.error.fields);
        toast.error('Could not save the row', { description: res.error.message });
        return done(false);
    }
    const updated = res.data[0];
    if (updated) rows.value = rows.value.map((r) => (r === row ? updated : r));
    toast.success('Row saved');
    done(true);
}

async function insertRow(values: RowData, done: RowDone) {
    const t = table.value!;
    const res = await tp.from(t.name).insert(values);
    if (res.error) {
        if (res.error.fields) return done(false, res.error.fields);
        toast.error('Could not insert the row', { description: res.error.message });
        return done(false);
    }
    toast.success(`Inserted ${pluralize(res.data.length, 'row')} into ${t.name}`);
    done(true);
    await load();
    router.reload({ only: ['tables'] });
}

async function deleteRows(target: RowData[]) {
    const t = table.value!;
    if (!target.length) return;
    const ok = await confirm({
        title: `Delete ${pluralize(target.length, 'row')}?`,
        description: `This permanently removes ${target.length === 1 ? 'the row' : 'these rows'} from ${t.name}. Before-delete hooks still run and may reject it.`,
        confirmText: 'Delete',
        destructive: true,
    });
    if (!ok) return;

    let deleted = 0;
    if (pk.value.length === 1) {
        const key = pk.value[0]!;
        const res = await tp
            .from(t.name)
            .delete()
            .in(
                key,
                target.map((r) => r[key]),
            );
        if (res.error) {
            toast.error('Could not delete rows', { description: res.error.message });
            return;
        }
        deleted = res.data.length;
    } else {
        for (const row of target) {
            const res = await match(tp.from(t.name).delete(), row);
            if (res.error) {
                toast.error('Could not delete a row', { description: res.error.message });
                break;
            }
            deleted += res.data.length;
        }
    }
    toast.success(`Deleted ${pluralize(deleted, 'row')}`);
    rowOpen.value = false;
    await load();
    router.reload({ only: ['tables'] });
}

const usersOf = (list: RowData[]): UserRef[] => {
    const found = new Map<string, UserRef>();
    for (const row of list) {
        const user = table.value && userOf(table.value, row);
        if (user) found.set(user.id, user);
    }
    return [...found.values()];
};

async function changeUsers(action: 'signOut' | 'remove', target: RowData[]) {
    if (!(await users[action](usersOf(target)))) return;
    rowOpen.value = false;
    usersChanged();
}

function usersChanged() {
    load();
    router.reload({ only: ['tables', 'system_tables'] });
}

/** The rows of a system table that belong to the user in row. */
function userRows(systemTable: string, row: RowData) {
    return `/project/${ref_.value}/editor/${systemTable}?user_id=eq.${encodeURIComponent(String(row.id))}`;
}

const selectedRows = computed(() => rows.value.filter((r, i) => selected.value.has(rowKey(r, i))));

function sortBy(column: string, ascending: boolean) {
    sorts.value = [{ column, ascending }, ...sorts.value.filter((s) => s.column !== column)];
}

function addColumn() {
    editingColumn.value = null;
    columnOpen.value = true;
}

function editColumn(c: Column) {
    editingColumn.value = c;
    columnOpen.value = true;
}

function renameColumn(c: Column) {
    renamingColumn.value = c;
    renameColumnOpen.value = true;
}

async function submitColumnRename(name: string): Promise<string | null> {
    const t = table.value!;
    const c = renamingColumn.value!;
    const res = await api.patch<Table>(`/tables/${encodeURIComponent(t.name)}/columns/${encodeURIComponent(c.name)}`, { name });
    if (res.error) return res.error.message;
    toast.success(`Renamed ${c.name} to ${name}`);
    sorts.value = sorts.value.filter((s) => s.column !== c.name);
    filters.value = filters.value.filter((f) => f.column !== c.name);
    router.reload({ only: ['tables', 'table'] });
    return null;
}

async function dropColumn(c: Column) {
    const t = table.value!;
    const ok = await confirm({
        title: `Drop column ${c.name}?`,
        description: `Its data in every row of ${t.name} is deleted. Anything reading this column (functions, clients, webhooks) will see it disappear.`,
        confirmText: 'Drop column',
        destructive: true,
        typeToConfirm: c.name,
    });
    if (!ok) return;
    const res = await api.del<Table>(`/tables/${encodeURIComponent(t.name)}/columns/${encodeURIComponent(c.name)}`);
    if (res.error) {
        toast.error('Could not drop the column', { description: res.error.message });
        return;
    }
    toast.success(`Dropped column ${c.name}`);
    sorts.value = sorts.value.filter((s) => s.column !== c.name);
    filters.value = filters.value.filter((f) => f.column !== c.name);
    router.reload({ only: ['tables', 'table'] });
}

/** Toggles a column's API access flag. Flag-only PATCHes don't rebuild the table. */
async function toggleAccess(c: Column, flag: 'hidden' | 'read_only', value: boolean) {
    const t = table.value!;
    const res = await api.patch<Table>(`/tables/${encodeURIComponent(t.name)}/columns/${encodeURIComponent(c.name)}`, {
        [flag]: value,
    });
    if (res.error) {
        toast.error('Could not change column access', { description: res.error.message });
        return;
    }
    const what =
        flag === 'hidden'
            ? value
                ? 'is now hidden from clients'
                : 'is visible to clients again'
            : value
              ? 'is now read-only for clients'
              : 'is writable by clients again';
    toast.success(`${c.name} ${what}`);
    router.reload({ only: ['tables', 'table'] });
}

async function submitTableRename(name: string): Promise<string | null> {
    const t = table.value!;
    const res = await api.patch<Table>(`/tables/${encodeURIComponent(t.name)}`, { name });
    if (res.error) return res.error.message;
    toast.success(`Renamed ${t.name} to ${name}`);
    router.visit(`/project/${ref_.value}/editor/${encodeURIComponent(name)}`, { replace: true });
    return null;
}

async function dropTable() {
    const t = table.value!;
    const ok = await confirm({
        title: `Drop ${t.type === 'view' ? 'view' : 'table'} ${t.name}?`,
        description: `This deletes ${t.name} and all ${formatNumber(t.row_count)} of its rows. It cannot be undone.`,
        confirmText: `Drop ${t.type === 'view' ? 'view' : 'table'}`,
        destructive: true,
        typeToConfirm: t.name,
    });
    if (!ok) return;
    const res = await api.del(`/tables/${encodeURIComponent(t.name)}`);
    if (res.error) {
        toast.error('Could not drop the table', { description: res.error.message });
        return;
    }
    toast.success(`Dropped ${t.name}`);
    router.visit(`/project/${ref_.value}/editor`, { replace: true });
}

async function addCommonFields() {
    const fields = missingUserFields.value;
    if (!fields.length) return;
    const ok = await confirm({
        title: 'Add common profile fields?',
        description: `Adds ${fields.map((f) => f.name).join(', ')} to users. role is read-only for end users and defaults to 'member'; username is unique. You can change or drop any of them later.`,
        confirmText: `Add ${pluralize(fields.length, 'column')}`,
    });
    if (!ok) return;
    addingFields.value = true;
    const added: string[] = [];
    for (const field of fields) {
        const res = await api.post<Table>('/tables/users/columns', field);
        if (res.error) {
            toast.error(`Could not add ${field.name}`, { description: res.error.message });
            break;
        }
        added.push(field.name);
    }
    addingFields.value = false;
    if (added.length) toast.success(`Added ${added.join(', ')}`);
    router.reload({ only: ['tables', 'table'] });
}

function showRow(row: RowData) {
    openRow.value = row;
    rowOpen.value = true;
}

function newRow() {
    openRow.value = null;
    rowOpen.value = true;
}
</script>

<template>
    <ProjectLayout title="Table editor" sidebar-title="Table editor" flush>
        <template #sidebar>
            <TableList
                :tables="tables"
                :system-tables="system_tables"
                :active="table?.name"
                :project-ref="ref_"
                :link-query="view === 'hooks' ? '?view=hooks' : ''"
                @create="createOpen = true"
            />
        </template>

        <!-- No tables at all -->
        <div v-if="!tables.length && !table" class="flex flex-1 items-center justify-center p-6">
            <EmptyState
                :icon="Table2"
                title="Create your first table"
                class="w-full max-w-lg"
            >
                <Button @click="createOpen = true"><Plus /> New table</Button>
                <Button variant="outline" as-child>
                    <Link :href="`/project/${ref_}/sql`"><Code2 /> Use the SQL editor</Link>
                </Button>
                <template #description>
                    Tables get a REST API, realtime events and MCP tools the moment they exist.
                    <span class="mt-2 flex items-center justify-center gap-1.5 text-xs">
                        <Bot class="size-3.5" /> Or ask your agent:
                        <Link :href="`/project/${ref_}/mcp`" class="text-brand-text hover:underline">connect it over MCP</Link>
                    </span>
                </template>
            </EmptyState>
        </div>

        <!-- Tables exist but none selected -->
        <div v-else-if="!table" class="flex flex-1 items-center justify-center p-6">
            <div class="flex w-full max-w-lg flex-col gap-4">
                <EmptyState :icon="Rows3" title="Select a table" description="Pick a table from the sidebar to browse and edit its rows." compact>
                    <Button size="sm" @click="createOpen = true"><Plus /> New table</Button>
                </EmptyState>
                <div class="grid gap-1.5 sm:grid-cols-2">
                    <Link
                        v-for="t in tables.slice(0, 8)"
                        :key="t.name"
                        :href="`/project/${ref_}/editor/${encodeURIComponent(t.name)}`"
                        class="flex items-center gap-2 rounded-md border bg-card px-3 py-2 hover:border-border-strong hover:bg-accent/40"
                    >
                        <component :is="t.type === 'view' ? Eye : Table2" class="size-4 text-muted-foreground" />
                        <span class="truncate font-mono text-xs">{{ t.name }}</span>
                        <span class="ml-auto text-[11px] text-muted-foreground tabular-nums">{{ pluralize(t.row_count, 'row') }}</span>
                    </Link>
                </div>
            </div>
        </div>

        <template v-else>
            <!-- Toolbar -->
            <div class="flex min-h-11 shrink-0 flex-wrap items-center gap-1.5 border-b bg-background px-3 py-1.5">
                <div class="mr-1 flex min-w-0 items-center gap-2">
                    <component
                        :is="isView ? Eye : isSystem ? Lock : usersTable ? UsersRound : Table2"
                        class="size-4 shrink-0 text-muted-foreground"
                    />
                    <h1 class="truncate font-mono text-sm font-medium">{{ table.name }}</h1>
                    <span v-if="isView" class="rounded border px-1 text-[10px] text-muted-foreground">view · read-only</span>
                    <span v-if="isSystem" class="rounded border px-1 text-[10px] whitespace-nowrap text-muted-foreground">system · read-only</span>
                    <DropdownMenu>
                        <DropdownMenuTrigger as-child>
                            <Button variant="ghost" size="icon-xs" aria-label="Table options"><MoreHorizontal /></Button>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent align="start" class="w-52">
                            <DropdownMenuItem @select="copy(table.name, 'Table name copied')"><Copy /> Copy name</DropdownMenuItem>
                            <DropdownMenuItem @select="definitionOpen = true"><Code2 /> View definition</DropdownMenuItem>
                            <DropdownMenuItem v-if="!isSystem" as-child>
                                <Link :href="`/project/${ref_}/docs/table-${encodeURIComponent(table.name)}`"><BookOpen /> API reference</Link>
                            </DropdownMenuItem>
                            <template v-if="schemaEditable">
                                <DropdownMenuSeparator />
                                <DropdownMenuItem v-if="!usersTable" @select="renameTableOpen = true">
                                    <TextCursorInput /> Rename table
                                </DropdownMenuItem>
                                <DropdownMenuItem @select="addColumn"><Plus /> Add column</DropdownMenuItem>
                            </template>
                            <template v-if="!usersTable && !isSystem">
                                <DropdownMenuSeparator />
                                <DropdownMenuItem class="text-destructive focus:text-destructive" @select="dropTable">
                                    <Trash2 /> Drop {{ isView ? 'view' : 'table' }}
                                </DropdownMenuItem>
                            </template>
                        </DropdownMenuContent>
                    </DropdownMenu>
                </div>
                <div v-if="!isSystem" role="tablist" aria-label="Table view" class="flex h-7 items-center rounded-md border bg-muted p-0.5">
                    <button
                        v-for="v in (['data', 'hooks'] as const)"
                        :key="v"
                        type="button"
                        role="tab"
                        :aria-selected="view === v"
                        :class="
                            cn(
                                'flex h-full items-center gap-1.5 rounded px-2.5 text-xs text-muted-foreground transition-colors hover:text-foreground',
                                view === v && 'bg-accent text-foreground shadow-xs',
                            )
                        "
                        @click="setView(v)"
                    >
                        <component :is="v === 'data' ? Rows3 : Zap" class="size-3.5" />
                        {{ v === 'data' ? 'Data' : 'Hooks' }}
                        <span
                            v-if="v === 'hooks' && hookCount"
                            class="rounded-full bg-brand/15 px-1.5 text-[10px] leading-4 font-medium text-brand-text tabular-nums"
                            :aria-label="`${hookCount} hooks`"
                            >{{ hookCount }}</span
                        >
                    </button>
                </div>
                <template v-if="view === 'data'">
                <div class="h-5 w-px bg-border" />
                <FilterPopover v-model="filters" :columns="queryable" />
                <SortPopover v-model="sorts" :columns="queryable" />
                <template v-if="editable || listsUsers">
                    <div class="h-5 w-px bg-border" />
                    <Button v-if="listsUsers" size="sm" @click="addUserOpen = true"><UserPlus /> Add user</Button>
                    <Button v-else size="sm" @click="newRow"><Plus /> Insert row</Button>
                    <Button
                        v-if="schemaEditable"
                        variant="outline"
                        size="sm"
                        @click="addColumn"
                    >
                        <Plus /> Column
                    </Button>
                    <Button
                        v-if="usersTable && missingUserFields.length"
                        variant="outline"
                        size="sm"
                        :disabled="addingFields"
                        @click="addCommonFields"
                    >
                        <Sparkles /> Add common fields
                    </Button>
                </template>
                </template>
                <div v-if="view === 'data'" class="ml-auto flex items-center gap-1.5">
                    <template v-if="selectedRows.length && (listsUsers || listsSessions)">
                        <Button variant="outline" size="sm" @click="changeUsers('signOut', selectedRows)">
                            <LogOut /> Sign out {{ pluralize(usersOf(selectedRows).length, 'user') }}
                        </Button>
                        <Button v-if="listsUsers" variant="destructive" size="sm" @click="changeUsers('remove', selectedRows)">
                            <Trash2 /> Delete {{ pluralize(selectedRows.length, 'user') }}
                        </Button>
                    </template>
                    <Button
                        v-else-if="selectedRows.length"
                        variant="destructive"
                        size="sm"
                        @click="deleteRows(selectedRows)"
                    >
                        <Trash2 /> Delete {{ pluralize(selectedRows.length, 'row') }}
                    </Button>
                    <Tooltip>
                        <TooltipTrigger as-child>
                            <Button variant="ghost" size="icon-sm" aria-label="Refresh rows" :disabled="loading" @click="load">
                                <RefreshCw :class="loading && 'animate-spin'" />
                            </Button>
                        </TooltipTrigger>
                        <TooltipContent>Refresh</TooltipContent>
                    </Tooltip>
                </div>
            </div>
            <HooksPanel
                v-if="view === 'hooks'"
                :table="table.name"
                :is-view="isView"
                :owner="table.columns.find((c) => c.owner)?.name"
            />

            <template v-else>
            <p v-if="usersTable" class="shrink-0 border-b bg-info/10 px-3 py-1.5 text-xs text-muted-foreground">
                <span class="font-medium text-foreground">One row per end user.</span>
                Add columns for profile fields: sign-up data, <code class="font-mono">getUser</code> and
                <code class="font-mono">updateUser</code> use them. Columns with a lock are kept in sync by Auth. End
                users read and update only their own row. Set up how they sign in under
                <Link :href="`/project/${ref_}/auth`" class="text-brand-text hover:underline">Authentication</Link>.
            </p>
            <p v-else-if="isSystem" class="shrink-0 border-b bg-info/10 px-3 py-1.5 text-xs text-muted-foreground">
                {{ table.about }} Tidepool manages this table; secrets are masked.
            </p>
            <p v-else-if="!editable && !isView" class="shrink-0 border-b bg-warning/10 px-3 py-1.5 text-xs text-warning">
                This table has no primary key, so rows can't be edited here. Use the SQL editor, or recreate it with a primary key.
            </p>

            <div v-if="loadError" class="flex flex-1 items-center justify-center p-6">
                <EmptyState :icon="Rows3" title="Couldn't load rows" :description="loadError">
                    <Button variant="outline" size="sm" @click="load"><RefreshCw /> Try again</Button>
                </EmptyState>
            </div>

            <RowsGrid
                v-else
                v-model:selected="selected"
                :columns="table.columns"
                :rows="rows"
                :row-key="rowKey"
                :loading="loading"
                :editable="editable"
                :selectable="editable || listsUsers || listsSessions"
                :schema-editable="schemaEditable"
                :sort="sorts"
                :offset="pageIndex * pageSize"
                @save="saveCell"
                @open-row="showRow"
                @sort-by="sortBy"
                @edit-column="editColumn"
                @rename-column="renameColumn"
                @drop-column="dropColumn"
                @toggle-access="toggleAccess"
                @add-column="addColumn"
            >
                <template #empty>
                    <div class="sticky left-0 flex w-full max-w-[100vw] justify-center p-10 md:max-w-[calc(100vw-4rem)] lg:max-w-[calc(100vw-19rem)]">
                        <EmptyState
                            v-if="filters.length"
                            :icon="Rows3"
                            title="No rows match your filters"
                            description="Try loosening a condition, or clear the filters."
                            compact
                        >
                            <Button variant="outline" size="sm" @click="filters = []">Clear filters</Button>
                        </EmptyState>
                        <EmptyState
                            v-else-if="listsUsers"
                            :icon="UsersRound"
                            title="No users yet"
                            description="A row appears here when someone signs up, or when you add a user."
                            compact
                        >
                            <Button size="sm" @click="addUserOpen = true"><UserPlus /> Add user</Button>
                        </EmptyState>
                        <EmptyState
                            v-else-if="isSystem"
                            :icon="Lock"
                            title="Nothing here yet"
                            description="Tidepool adds rows as your project needs them."
                            compact
                        />
                        <EmptyState
                            v-else
                            :icon="Rows3"
                            :title="`${table.name} is empty`"
                            description="Insert a row here, POST to the REST API, or let an agent seed it over MCP."
                            compact
                        >
                            <Button v-if="editable" size="sm" @click="newRow"><Plus /> Insert row</Button>
                        </EmptyState>
                    </div>
                </template>
            </RowsGrid>

            <!-- Pagination -->
            <footer class="flex shrink-0 flex-wrap items-center gap-3 border-t bg-surface px-3 py-1.5 text-xs text-muted-foreground">
                <span class="tabular-nums" aria-live="polite">
                    <template v-if="loading && !rows.length">Loading…</template>
                    <template v-else-if="total !== null">
                        {{ rows.length ? `Rows ${formatNumber(from)}–${formatNumber(to)} of ${formatNumber(total)}` : `0 of ${formatNumber(total)} rows` }}
                    </template>
                    <template v-else>{{ pluralize(rows.length, 'row') }}</template>
                </span>
                <span v-if="selectedRows.length" class="text-foreground">· {{ selectedRows.length }} selected</span>
                <div class="ml-auto flex items-center gap-2">
                    <span class="hidden sm:inline">Rows per page</span>
                    <Select :model-value="String(pageSize)" @update:model-value="pageSize = Number($event)">
                        <SelectTrigger size="sm" class="h-6 w-[72px] text-xs" aria-label="Rows per page"><SelectValue /></SelectTrigger>
                        <SelectContent>
                            <SelectItem v-for="n in [25, 50, 100, 500]" :key="n" :value="String(n)">{{ n }}</SelectItem>
                        </SelectContent>
                    </Select>
                    <span class="tabular-nums">Page {{ pageIndex + 1 }}{{ pageCount ? ` of ${pageCount}` : '' }}</span>
                    <Button variant="outline" size="icon-xs" aria-label="Previous page" :disabled="pageIndex === 0 || loading" @click="pageIndex--">
                        <ChevronLeft />
                    </Button>
                    <Button
                        variant="outline"
                        size="icon-xs"
                        aria-label="Next page"
                        :disabled="loading || (pageCount !== null ? pageIndex + 1 >= pageCount : rows.length < pageSize)"
                        @click="pageIndex++"
                    >
                        <ChevronRight />
                    </Button>
                </div>
            </footer>
            </template>

            <RowSheet
                v-model:open="rowOpen"
                :table="table"
                :row="openRow"
                :readonly="!editable"
                @insert="insertRow"
                @update="updateRow"
                @delete="(r) => deleteRows([r])"
            >
                <template v-if="listsUsers" #links="{ row }">
                    <div class="flex gap-3 text-xs">
                        <Link :href="userRows('_tp_sessions', row)" class="text-brand-text hover:underline">Sessions</Link>
                        <Link :href="userRows('_tp_identities', row)" class="text-brand-text hover:underline">Connected accounts</Link>
                    </div>
                </template>
                <template v-if="listsUsers || listsSessions" #actions="{ row }">
                    <Button v-if="listsUsers" type="button" variant="destructive" size="sm" @click="changeUsers('remove', [row])">
                        <Trash2 /> Delete user
                    </Button>
                    <Button type="button" variant="outline" size="sm" @click="changeUsers('signOut', [row])">
                        <LogOut /> Sign out everywhere
                    </Button>
                </template>
            </RowSheet>
            <ColumnSheet v-model:open="columnOpen" :table="table" :tables="tables" :column="editingColumn" />
            <RenameDialog
                v-model:open="renameTableOpen"
                :title="`Rename ${table.name}`"
                description="REST URLs, realtime subscriptions, hooks and webhooks that use the old name will stop matching."
                label="New table name"
                :current="table.name"
                :submit="submitTableRename"
            />
            <RenameDialog
                v-if="renamingColumn"
                v-model:open="renameColumnOpen"
                :title="`Rename column ${renamingColumn.name}`"
                description="Clients and functions that read the old column name will need updating."
                label="New column name"
                :current="renamingColumn.name"
                :submit="submitColumnRename"
            />
            <Dialog v-model:open="definitionOpen">
                <DialogContent class="sm:max-w-2xl">
                    <DialogHeader>
                        <DialogTitle>Definition of {{ table.name }}</DialogTitle>
                        <DialogDescription>The SQL stored in the schema. Edit structure with the column tools or the SQL editor.</DialogDescription>
                    </DialogHeader>
                    <CodeBlock :code="table.sql || '-- no SQL recorded'" language="sql" :title="`${table.name}.sql`" class="max-h-[60vh] overflow-auto" />
                </DialogContent>
            </Dialog>
        </template>

        <AddUserDialog v-model:open="addUserOpen" @added="usersChanged" />
        <CreateTableDialog v-model:open="createOpen" :tables="tables" />
    </ProjectLayout>
</template>
