<script setup lang="ts">
import { router, usePage } from '@inertiajs/vue3';
import { ChevronDown, Eraser, Loader2, Play, Plus, Save, X } from '@lucide/vue';
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue';
import { toast } from 'vue-sonner';
import CodeEditor from '@/components/CodeEditor.vue';
import Field from '@/components/Field.vue';
import { useSqlHistory, useStored, type HistoryEntry } from '@/components/sql/history';
import { splitStatements } from '@/components/sql/split';
import SqlResults from '@/components/sql/SqlResults.vue';
import SqlSidebar from '@/components/sql/SqlSidebar.vue';
import type { RunState } from '@/components/sql/types';
import { Button } from '@/components/ui/button';
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from '@/components/ui/dialog';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Input } from '@/components/ui/input';
import { useApi } from '@/composables/useApi';
import { confirm } from '@/composables/useConfirm';
import ProjectLayout from '@/layouts/ProjectLayout.vue';
import { cn } from '@/lib/utils';
import type { ProjectProps, SavedQuery, SqlResult, Table } from '@/types';

const props = defineProps<{ schema: Table[]; queries: SavedQuery[] }>();

const page = usePage<ProjectProps>();
const ref_ = page.props.project.ref;
const api = useApi();
const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform);
const modKey = isMac ? '⌘' : 'Ctrl';

const completionSchema = computed(() =>
    Object.fromEntries((props.schema ?? []).map((t) => [t.name, t.columns.map((c) => c.name)])),
);

// ---- Saved queries -------------------------------------------------------

const saved = ref<SavedQuery[]>([...(props.queries ?? [])]);
const sortSaved = () => saved.value.sort((a, b) => a.name.localeCompare(b.name));

// ---- Editor tabs (kept in this browser) ------------------------------------

interface EditorTab {
    id: string;
    name: string;
    sql: string;
    savedId?: number;
    /** The SQL as last saved, for the unsaved-changes dot. */
    savedSql?: string;
}

const newId = () => Math.random().toString(36).slice(2, 10);
const blankTab = (n = 1): EditorTab => ({ id: newId(), name: n > 1 ? `Untitled ${n}` : 'Untitled', sql: '' });

const tabs = useStored<EditorTab[]>(`tidepool.sql.tabs.${ref_}`, [blankTab()]);
const removedTemplates = ['Create table with vector column', 'Vector similarity search', 'Insert sample rows', 'Count rows per table', 'JSON extraction', 'Recent changes', 'Create index', 'Upsert with ON CONFLICT', 'Transaction'];
tabs.value = tabs.value.filter((t) => t.savedId || !removedTemplates.includes(t.name));
if (!tabs.value.length) tabs.value = [blankTab()];
const activeId = useStored<string>(`tidepool.sql.active.${ref_}`, tabs.value[0]!.id);
if (!tabs.value.some((t) => t.id === activeId.value)) activeId.value = tabs.value[0]!.id;

const active = computed(() => tabs.value.find((t) => t.id === activeId.value) ?? tabs.value[0]!);
const isDirty = (t: EditorTab) => (t.savedId ? t.sql !== t.savedSql : t.sql.trim() !== '');

function newTab(init: Partial<EditorTab> = {}) {
    const untitled = tabs.value.filter((t) => t.name.startsWith('Untitled')).length;
    const tab = { ...blankTab(untitled + 1), ...init };
    // Reuse an empty, unsaved active tab instead of piling up blanks.
    if (!active.value.sql.trim() && !active.value.savedId) {
        Object.assign(active.value, { ...tab, id: active.value.id });
    } else {
        tabs.value.push(tab);
        activeId.value = tab.id;
    }
    nextTick(() => editor.value?.focus());
}

function closeTab(tab: EditorTab) {
    const i = tabs.value.findIndex((t) => t.id === tab.id);
    tabs.value.splice(i, 1);
    delete runs.value[tab.id];
    if (!tabs.value.length) tabs.value.push(blankTab());
    if (activeId.value === tab.id) activeId.value = tabs.value[Math.max(0, i - 1)]!.id;
}

function openSaved(query: SavedQuery) {
    const existing = tabs.value.find((t) => t.savedId === query.id);
    if (existing) {
        activeId.value = existing.id;
        return;
    }
    newTab({ name: query.name, sql: query.sql, savedId: query.id, savedSql: query.sql });
}

function openTable(name: string) {
    const sql = `SELECT * FROM "${name.replaceAll('"', '""')}" LIMIT 100;`;
    newTab({ name, sql });
    nextTick(() => void execute());
}

function openHistory(h: HistoryEntry) {
    newTab({ name: 'From history', sql: h.sql });
}

// ---- Running ---------------------------------------------------------------

const editor = ref<InstanceType<typeof CodeEditor>>();
const runs = ref<Record<string, RunState>>({});
const running = ref(false);
const run = computed(() => runs.value[active.value.id] ?? null);
const history = useSqlHistory(ref_);
/** Where the last run's text started in the document, to map statement ranges back. */
const lastRun = ref<{ tabId: string; text: string; offset: number } | null>(null);

async function execute() {
    if (running.value) return;
    // Only the visible tab runs: a selection in its editor, else that tab's whole script.
    const picked = editor.value?.selectionOrAll();
    const sel = picked?.isSelection ? picked : { text: active.value.sql, offset: 0, isSelection: false };
    const text = sel.text;
    if (!text.trim()) {
        toast.info('Write a query first', { description: `Then press ${modKey}↵ to run it.` });
        return;
    }
    const tabId = active.value.id;
    lastRun.value = { tabId, text, offset: sel.offset };
    running.value = true;
    const started = performance.now();
    const res = await api.post<{ results: SqlResult[] }>('/sql', { query: text });
    const totalMs = performance.now() - started;
    running.value = false;

    const statements = splitStatements(text);
    if (res.error) {
        const body = res.error.body as { results?: SqlResult[] } | undefined;
        const index = res.error.statement_index;
        runs.value[tabId] = {
            results: body?.results ?? [],
            error: {
                code: res.error.code,
                message: res.error.message,
                statementIndex: index,
                statement: index !== undefined ? statements[index]?.text : undefined,
            },
            totalMs,
            ranAt: new Date().toISOString(),
        };
        const succeeded = index ?? body?.results?.length ?? 0;
        history.add({
            sql: text,
            durationMs: totalMs,
            ok: false,
            statements: statements.length,
            succeeded,
            error: res.error.message,
        });
        if (index !== undefined) showError();
        if (statements.slice(0, succeeded).some((s) => isDDL(s.text))) refreshSchema();
        return;
    }

    const results = res.data.results ?? [];
    runs.value[tabId] = { results, error: null, totalMs, ranAt: new Date().toISOString() };
    const last = results[results.length - 1];
    history.add({
        sql: text,
        durationMs: totalMs,
        ok: true,
        statements: results.length,
        rows: last?.columns?.length ? (last.rows?.length ?? 0) : undefined,
    });
    if (statements.some((s) => isDDL(s.text))) refreshSchema();
}

function isDDL(sql: string) {
    return /^\s*(CREATE|ALTER|DROP)\b/i.test(sql.replace(/^(\s*(--[^\n]*\n|\/\*[\s\S]*?\*\/))*/, ''));
}

/** Reloads the schema prop so the Tables list and autocomplete follow DDL. */
function refreshSchema() {
    router.reload({ only: ['schema'] });
}

/** Selects the failing statement in the editor. */
function showError() {
    const r = run.value;
    const last = lastRun.value;
    if (!r?.error || r.error.statementIndex === undefined || !last || last.tabId !== active.value.id) return;
    const st = splitStatements(last.text)[r.error.statementIndex];
    if (st) nextTick(() => editor.value?.select(last.offset + st.from, last.offset + st.to));
}

// ---- Saving ----------------------------------------------------------------

const saveOpen = ref(false);
const saveName = ref('');
const saving = ref(false);
const saveAsNew = ref(false);

async function save(asNew = false) {
    const tab = active.value;
    if (!tab.sql.trim()) {
        toast.info('Nothing to save yet');
        return;
    }
    if (tab.savedId && !asNew) {
        saving.value = true;
        const res = await api.patch<SavedQuery>(`/queries/${tab.savedId}`, { sql: tab.sql });
        saving.value = false;
        if (res.error) return toast.error('Could not save the query', { description: res.error.message });
        tab.savedSql = tab.sql;
        const i = saved.value.findIndex((q) => q.id === tab.savedId);
        if (i >= 0) saved.value[i] = res.data;
        toast.success(`Saved ${tab.name}`);
        return;
    }
    saveAsNew.value = asNew;
    saveName.value = tab.name.startsWith('Untitled') || tab.name === 'From history' ? '' : asNew ? `${tab.name} (copy)` : tab.name;
    saveOpen.value = true;
}

async function submitSave() {
    const name = saveName.value.trim();
    if (!name) {
        toast.error('Give the query a name');
        return;
    }
    const tab = active.value;
    saving.value = true;
    const res = await api.post<SavedQuery>('/queries', { name, sql: tab.sql });
    saving.value = false;
    if (res.error) return toast.error('Could not save the query', { description: res.error.message });
    saved.value.push(res.data);
    sortSaved();
    Object.assign(tab, { name: res.data.name, savedId: res.data.id, savedSql: res.data.sql });
    saveOpen.value = false;
    toast.success(`Saved ${res.data.name}`);
}

async function renameSaved(query: SavedQuery, name: string) {
    const res = await api.patch<SavedQuery>(`/queries/${query.id}`, { name });
    if (res.error) return toast.error('Could not rename the query', { description: res.error.message });
    const i = saved.value.findIndex((q) => q.id === query.id);
    if (i >= 0) saved.value[i] = res.data;
    sortSaved();
    for (const t of tabs.value) if (t.savedId === query.id) t.name = res.data.name;
}

async function deleteSaved(query: SavedQuery) {
    const ok = await confirm({
        title: `Delete "${query.name}"?`,
        description: 'The saved query is removed for everyone on this project. Open tabs keep their text.',
        confirmText: 'Delete query',
        destructive: true,
    });
    if (!ok) return;
    const res = await api.del(`/queries/${query.id}`);
    if (res.error) return toast.error('Could not delete the query', { description: res.error.message });
    saved.value = saved.value.filter((q) => q.id !== query.id);
    for (const t of tabs.value) {
        if (t.savedId === query.id) {
            t.savedId = undefined;
            t.savedSql = undefined;
        }
    }
    toast.success('Query deleted');
}

function clearEditor() {
    active.value.sql = '';
    delete runs.value[active.value.id];
    editor.value?.focus();
}

// ---- Resizable split -------------------------------------------------------

const container = ref<HTMLElement>();
const resultsHeight = useStored<number>('tidepool.sql.results-height', 320);
let dragStart: { y: number; h: number } | null = null;

function clampHeight(h: number) {
    const total = container.value?.clientHeight ?? 800;
    return Math.min(Math.max(h, 120), Math.max(160, total - 140));
}

function onPointerDown(e: PointerEvent) {
    dragStart = { y: e.clientY, h: resultsHeight.value };
    (e.target as HTMLElement).setPointerCapture(e.pointerId);
}
function onPointerMove(e: PointerEvent) {
    if (!dragStart) return;
    resultsHeight.value = clampHeight(dragStart.h - (e.clientY - dragStart.y));
}
function onPointerUp() {
    dragStart = null;
}
function onSplitKey(e: KeyboardEvent) {
    if (e.key === 'ArrowUp') resultsHeight.value = clampHeight(resultsHeight.value + 24);
    else if (e.key === 'ArrowDown') resultsHeight.value = clampHeight(resultsHeight.value - 24);
    else return;
    e.preventDefault();
}

// Warn before leaving the page with unsaved saved-query edits.
function beforeUnload(e: BeforeUnloadEvent) {
    if (tabs.value.some((t) => t.savedId && t.sql !== t.savedSql)) e.preventDefault();
}
window.addEventListener('beforeunload', beforeUnload);
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload));

watch(activeId, () => nextTick(() => editor.value?.focus()));
</script>

<template>
    <ProjectLayout title="SQL editor" sidebar-title="SQL editor" flush>
        <template #sidebar>
            <SqlSidebar
                :queries="saved"
                :history="history.entries.value"
                :tables="schema ?? []"
                :active-saved-id="active.savedId"
                @new="newTab()"
                @open="openSaved"
                @rename="renameSaved"
                @delete="deleteSaved"
                @table="openTable"
                @history="openHistory"
                @clear-history="history.clear()"
                @insert="(t) => editor?.insert(t)"
            />
        </template>

        <div ref="container" class="flex min-h-0 flex-1 flex-col">
            <!-- Tabs + toolbar -->
            <div class="flex h-11 shrink-0 items-stretch border-b bg-surface">
                <div class="flex min-w-0 flex-1 items-stretch overflow-x-auto" role="tablist" aria-label="Open queries">
                    <div
                        v-for="tab in tabs"
                        :key="tab.id"
                        :class="
                            cn(
                                'group flex max-w-52 shrink-0 items-center gap-1 border-r pr-1 pl-3 text-xs',
                                tab.id === active.id
                                    ? 'bg-background text-foreground shadow-[inset_0_-1px_0_var(--background),inset_0_2px_0_var(--brand)]'
                                    : 'text-muted-foreground hover:bg-accent/50 hover:text-foreground',
                            )
                        "
                    >
                        <button
                            type="button"
                            role="tab"
                            :aria-selected="tab.id === active.id"
                            class="flex min-w-0 items-center gap-1.5 py-2"
                            title="Shift-click or middle-click to close"
                            @click="$event.shiftKey ? closeTab(tab) : (activeId = tab.id)"
                            @auxclick.prevent="$event.button === 1 && closeTab(tab)"
                        >
                            <span class="truncate">{{ tab.name }}</span>
                            <span
                                v-if="isDirty(tab) && tab.savedId"
                                class="size-1.5 shrink-0 rounded-full bg-warning"
                                aria-label="Unsaved changes"
                            />
                        </button>
                        <button
                            type="button"
                            :aria-label="`Close ${tab.name}`"
                            class="flex size-5 items-center justify-center rounded text-subtle-foreground opacity-0 group-hover:opacity-100 hover:bg-accent hover:text-foreground focus-visible:opacity-100"
                            :class="tab.id === active.id && 'opacity-100'"
                            @click="closeTab(tab)"
                        >
                            <X class="size-3" />
                        </button>
                    </div>
                    <button
                        type="button"
                        aria-label="New query tab"
                        class="flex w-9 shrink-0 items-center justify-center text-muted-foreground hover:bg-accent/50 hover:text-foreground"
                        @click="newTab()"
                    >
                        <Plus class="size-3.5" />
                    </button>
                </div>
                <div class="flex shrink-0 items-center gap-1.5 border-l px-2">
                    <Button variant="ghost" size="sm" class="hidden sm:inline-flex" @click="clearEditor">
                        <Eraser /> Clear
                    </Button>
                    <div class="flex">
                        <Button variant="outline" size="sm" class="rounded-r-none" :disabled="saving" @click="save()">
                            <Loader2 v-if="saving" class="animate-spin" /><Save v-else /> Save
                        </Button>
                        <DropdownMenu>
                            <DropdownMenuTrigger as-child>
                                <Button variant="outline" size="icon-sm" class="rounded-l-none border-l-0" aria-label="More save options">
                                    <ChevronDown />
                                </Button>
                            </DropdownMenuTrigger>
                            <DropdownMenuContent align="end">
                                <DropdownMenuItem @select="save()">
                                    Save <span class="ml-auto pl-4 text-xs text-muted-foreground">{{ modKey }}S</span>
                                </DropdownMenuItem>
                                <DropdownMenuItem @select="save(true)">Save as new query…</DropdownMenuItem>
                                <DropdownMenuSeparator />
                                <DropdownMenuItem @select="clearEditor">Clear editor</DropdownMenuItem>
                            </DropdownMenuContent>
                        </DropdownMenu>
                    </div>
                    <Button size="sm" :disabled="running" @click="execute">
                        <Loader2 v-if="running" class="animate-spin" /><Play v-else />
                        Run
                        <kbd class="ml-0.5 hidden font-mono text-[10px] opacity-70 sm:inline">{{ modKey }}↵</kbd>
                    </Button>
                </div>
            </div>

            <!-- Editor -->
            <div class="min-h-0 flex-1">
                <CodeEditor
                    :key="active.id"
                    ref="editor"
                    v-model="active.sql"
                    language="sql"
                    :schema="completionSchema"
                    label="SQL query"
                    :placeholder="`Write SQL… ${modKey}↵ runs the selection, or everything`"
                    @run="execute"
                    @save="save()"
                />
            </div>

            <!-- Drag handle -->
            <div
                role="separator"
                aria-orientation="horizontal"
                aria-label="Resize results"
                tabindex="0"
                class="group relative h-1.5 shrink-0 cursor-row-resize border-t bg-surface outline-none hover:bg-brand/20 focus-visible:bg-brand/30"
                @pointerdown="onPointerDown"
                @pointermove="onPointerMove"
                @pointerup="onPointerUp"
                @pointercancel="onPointerUp"
                @keydown="onSplitKey"
            >
                <span class="absolute top-1/2 left-1/2 h-0.5 w-8 -translate-x-1/2 -translate-y-1/2 rounded bg-border-strong group-hover:bg-brand" />
            </div>

            <!-- Results -->
            <div class="shrink-0 border-t" :style="{ height: `${resultsHeight}px` }">
                <SqlResults :run="run" :running="running" :mod-key="modKey" @show-error="showError" />
            </div>
        </div>

        <Dialog v-model:open="saveOpen">
            <DialogContent class="sm:max-w-md">
                <form novalidate class="flex flex-col gap-4" @submit.prevent="submitSave">
                    <DialogHeader>
                        <DialogTitle>{{ saveAsNew ? 'Save as a new query' : 'Save query' }}</DialogTitle>
                        <DialogDescription>
                            Saved queries are shared with everyone on this project and listed in the sidebar.
                        </DialogDescription>
                    </DialogHeader>
                    <Field label="Name" for="save-query-name">
                        <Input id="save-query-name" v-model="saveName" placeholder="Active users this week" autofocus maxlength="255" />
                    </Field>
                    <DialogFooter>
                        <Button type="button" variant="outline" @click="saveOpen = false">Cancel</Button>
                        <Button type="submit" :disabled="saving">
                            <Loader2 v-if="saving" class="animate-spin" /> Save
                        </Button>
                    </DialogFooter>
                </form>
            </DialogContent>
        </Dialog>
    </ProjectLayout>
</template>
