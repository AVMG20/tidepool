<script setup lang="ts">
import { router, usePage } from '@inertiajs/vue3';
import {
    AlertTriangle,
    ArrowRight,
    Clock,
    Code2,
    FlaskConical,
    Globe,
    KeyRound,
    Loader2,
    Lock,
    Plus,
    Zap,
} from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import { toast } from 'vue-sonner';
import CodeBlock from '@/components/CodeBlock.vue';
import EmptyState from '@/components/EmptyState.vue';
import Field from '@/components/Field.vue';
import JobsList from '@/components/functions/JobsList.vue';
import { functionTemplates, jobTemplate, type FunctionTemplate } from '@/components/functions/templates';
import HooksByTable from '@/components/hooks/HooksByTable.vue';
import { eventLabel, hookDescription, hookSlug, hookTemplate, parseEvent, PHASE_INFO, READ_INFO } from '@/components/hooks/templates';
import PageHeader from '@/components/PageHeader.vue';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { useApi } from '@/composables/useApi';
import ProjectLayout from '@/layouts/ProjectLayout.vue';
import { cronHint, formatUTC, timeUntil } from '@/lib/cron';
import { timeAgo } from '@/lib/format';
import { cn } from '@/lib/utils';
import {
    HOOK_EVENTS,
    type FunctionJob,
    type FunctionSchedule,
    type HookEvent,
    type ProjectProps,
    type Secret,
    type Table,
    type TestReport,
    type TidepoolFunction,
} from '@/types';

const props = defineProps<{ functions: TidepoolFunction[]; secrets: Secret[]; schedules: FunctionSchedule[]; jobs: FunctionJob[] }>();

const page = usePage<ProjectProps>();
const project = computed(() => page.props.project);
const api = useApi();
const editUrl = (slug: string) => `/project/${project.value.ref}/functions/${slug}`;

/** Up to four trigger chips per function, then a "+n" count. */
function hookChips(fn: TidepoolFunction) {
    const hooks = fn.hooks ?? [];
    return { shown: hooks.slice(0, 4), more: Math.max(0, hooks.length - 4) };
}

function scheduleTitle(fn: TidepoolFunction, schedule: string) {
    const s = (props.schedules ?? []).find((x) => x.function === fn.slug && x.schedule === schedule);
    const hint = cronHint(schedule);
    const next = s?.next_run ? `next ${formatUTC(s.next_run)} (${timeUntil(s.next_run)})` : 'paused';
    return [hint.description, next].filter(Boolean).join(' · ');
}

// ---- Tests ----------------------------------------------------------------

const testing = ref(false);
/** By slug, after "Run all tests". */
const reports = ref<Record<string, TestReport>>({});

async function runTests() {
    testing.value = true;
    const res = await api.post<TestReport[]>('/tests');
    testing.value = false;
    if (res.error) return toast.error('Could not run the tests', { description: res.error.message });
    reports.value = Object.fromEntries(res.data.map((r) => [r.function, r]));
    const failing = res.data.filter((r) => !r.ok).length;
    if (failing) toast.error(`The tests of ${failing} ${failing === 1 ? 'function' : 'functions'} failed`);
    else toast.success('All tests passed');
}

// ---- Create ---------------------------------------------------------------

type Kind = 'http' | 'hook' | 'job';

const KINDS: Record<Kind, { name: string; icon: typeof Globe; description: string }> = {
    http: { name: 'HTTP endpoint', icon: Globe, description: 'Called at /functions/v1/{ref}/{slug} by apps and webhooks.' },
    hook: { name: 'Table hook', icon: Zap, description: 'Runs before, after or on insert, update or delete of a table.' },
    job: { name: 'Background job', icon: Clock, description: 'Runs queued jobs with retries, and on a cron schedule.' },
};

const JOB_SLUG = 'scheduled-job';

const createOpen = ref(false);
const kind = ref<Kind | null>(null);
const template = ref<FunctionTemplate>(functionTemplates[0]!);
const slug = ref('');
const description = ref('');
const hookTable = ref('');
const hookEvent = ref<HookEvent>('before_insert');
const schedule = ref('');
const scheduleHint = computed(() => (schedule.value.trim() ? cronHint(schedule.value) : null));
const tables = ref<string[] | null>(null);
const creating = ref(false);
const createError = ref<string | null>(null);

const slugValid = computed(() => /^[a-z0-9][a-z0-9_-]{0,62}$/.test(slug.value));
const hookSource = computed(() => hookTemplate(hookTable.value || '*', hookEvent.value));
const hookHint = computed(() => {
    const p = parseEvent(hookEvent.value)!;
    const info = p.op === 'select' ? READ_INFO : PHASE_INFO[p.phase];
    return `${info.when}. ${info.can}`;
});

/** Opens the dialog; with a kind (and event) it skips the first question. */
function openCreate(preset: { kind?: Kind; template?: FunctionTemplate; event?: HookEvent } = {}) {
    kind.value = preset.kind ?? null;
    template.value = preset.template ?? functionTemplates[0]!;
    hookEvent.value = preset.event ?? 'before_insert';
    slug.value = '';
    description.value = '';
    schedule.value = preset.kind === 'job' ? '0 * * * *' : '';
    createError.value = null;
    createOpen.value = true;
    if (kind.value === 'hook') prefillHook();
    if (kind.value === 'job') slug.value = JOB_SLUG;
}

function choose(k: Kind) {
    kind.value = k;
    createError.value = null;
    if (k === 'hook') prefillHook();
    else slug.value = k === 'job' ? JOB_SLUG : '';
    if (k === 'job' && !schedule.value) schedule.value = '0 * * * *';
}


let lastPrefill = { slug: '', description: '' };
/** Prefills slug and description from the table and event, unless the user typed their own. */
function prefillHook() {
    const table = hookTable.value || '*';
    const next = { slug: hookSlug(table, hookEvent.value), description: hookDescription(table, hookEvent.value) };
    if (!slug.value || slug.value === lastPrefill.slug) slug.value = next.slug;
    if (!description.value || description.value === lastPrefill.description) description.value = next.description;
    lastPrefill = next;
}

watch([hookTable, hookEvent], () => {
    if (kind.value === 'hook') prefillHook();
});

watch(createOpen, async (open) => {
    if (!open || tables.value) return;
    const res = await api.get<Table[]>('/tables');
    tables.value = res.error ? [] : res.data.filter((t) => t.type !== 'view').map((t) => t.name);
    if (!hookTable.value) hookTable.value = tables.value[0] ?? '*';
});

async function create() {
    if (!kind.value) {
        createError.value = 'Choose an HTTP endpoint, a table hook or a background job first.';
        return;
    }
    if (!slugValid.value) {
        createError.value = 'Use 1-63 lowercase letters, digits, dashes or underscores, starting with a letter or digit.';
        return;
    }
    if (kind.value === 'job' && scheduleHint.value?.error) {
        createError.value = `Schedule: ${scheduleHint.value.error}`;
        return;
    }
    creating.value = true;
    createError.value = null;
    const body =
        kind.value === 'job'
            ? {
                  slug: slug.value,
                  description: description.value.trim() || 'Runs queued jobs and schedules.',
                  source: jobTemplate.replace('{slug}', slug.value),
                  http: false,
                  public: false,
                  hooks: [],
                  schedules: schedule.value.trim() ? [schedule.value.trim()] : [],
              }
            : kind.value === 'hook'
            ? {
                  slug: slug.value,
                  description: description.value.trim() || hookDescription(hookTable.value || '*', hookEvent.value),
                  source: hookSource.value,
                  http: false,
                  public: false,
                  enabled: true,
                  hooks: [{ table: hookTable.value || '*', event: hookEvent.value }],
              }
            : {
                  slug: slug.value,
                  description: description.value.trim() || template.value.description,
                  source: template.value.source,
                  http: template.value.http,
                  public: template.value.public,
                  hooks: [],
              };
    const res = await api.post<TidepoolFunction>('/functions', body);
    creating.value = false;
    if (res.error) {
        createError.value = res.error.message;
        return;
    }
    createOpen.value = false;
    toast.success(`Created ${res.data.slug}`);
    router.visit(editUrl(res.data.slug));
}

const starters: { name: string; description: string; preset: { kind: Kind; template?: FunctionTemplate; event?: HookEvent } }[] = [
    {
        name: 'HTTP endpoint',
        description: 'Answers requests at /functions/v1/{ref}/{slug}.',
        preset: { kind: 'http', template: functionTemplates[0]! },
    },
    {
        name: 'Validate writes',
        description: 'A before_insert hook that checks and enriches new rows.',
        preset: { kind: 'hook', event: 'before_insert' },
    },
    {
        name: 'Notify on insert',
        description: 'An on_insert hook that calls a webhook after commit.',
        preset: { kind: 'hook', event: 'on_insert' },
    },
    {
        name: 'Scheduled job',
        description: 'A Job that runs every hour and for work queued with ctx.Queue.',
        preset: { kind: 'job' },
    },
];

</script>

<template>
    <ProjectLayout title="Functions" width="wide">
        <PageHeader
            title="Functions"
            description="Go code that runs as HTTP endpoints and as hooks on row writes. Saving deploys instantly; there is no build step."
        >
            <Button v-if="functions.some((fn) => fn.tests)" variant="outline" :disabled="testing" @click="runTests">
                <Loader2 v-if="testing" class="animate-spin" /><FlaskConical v-else /> Run all tests
            </Button>
            <Button @click="openCreate()"><Plus /> New function</Button>
        </PageHeader>

        <div class="grid gap-6">
            <!-- Functions -->
            <section aria-labelledby="fn-heading" class="flex min-w-0 flex-col gap-3">
                <h2 id="fn-heading" class="sr-only">Your functions</h2>
                <p class="flex items-start gap-2 rounded-lg border bg-card px-3 py-2 text-xs text-muted-foreground">
                    <KeyRound class="mt-0.5 size-3.5 shrink-0 text-brand-text" />
                    <span>
                        Secrets for functions (API keys) live in
                        <Link :href="`/project/${project.ref}/settings#env`" class="font-medium text-foreground underline-offset-2 hover:underline">
                            Settings → Environment variables</Link
                        ><template v-if="secrets?.length"> ({{ secrets.length }} set)</template>. Read them with
                        <code class="font-mono text-foreground">ctx.Env("NAME")</code>.
                    </span>
                </p>

                <EmptyState
                    v-if="!functions.length"
                    :icon="Code2"
                    title="No functions yet"
                    description="Start from a template. Business rules belong in hooks: they run on every write, whether it comes from REST, MCP or the dashboard."
                >
                    <div class="mt-2 grid w-full max-w-2xl gap-2 text-left sm:grid-cols-2">
                        <button
                            v-for="c in starters"
                            :key="c.name"
                            type="button"
                            class="flex flex-col gap-1 rounded-lg border bg-card p-3 hover:border-border-strong hover:bg-accent/40"
                            @click="openCreate(c.preset)"
                        >
                            <span class="flex items-center gap-1.5 text-sm font-medium">
                                <component :is="KINDS[c.preset.kind].icon" class="size-3.5 text-brand-text" />
                                {{ c.name }}
                            </span>
                            <span class="text-xs wrap-anywhere text-muted-foreground">{{ c.description }}</span>
                        </button>
                    </div>
                </EmptyState>

                <ul v-else class="divide-y overflow-hidden rounded-lg border bg-card">
                    <li v-for="fn in functions" :key="fn.id">
                        <Link
                            :href="editUrl(fn.slug)"
                            class="group flex flex-col gap-2 px-4 py-3 hover:bg-accent/40 sm:flex-row sm:items-center sm:gap-4"
                        >
                            <div
                                :class="
                                    cn(
                                        'hidden size-8 shrink-0 items-center justify-center rounded-md border sm:flex',
                                        fn.build_error ? 'border-destructive/40 text-destructive' : 'bg-surface-2 text-muted-foreground',
                                    )
                                "
                            >
                                <AlertTriangle v-if="fn.build_error" class="size-4" />
                                <Code2 v-else class="size-4" />
                            </div>
                            <div class="flex min-w-0 flex-1 flex-col gap-1">
                                <div class="flex flex-wrap items-center gap-1.5">
                                    <span class="font-mono text-sm font-medium text-foreground">{{ fn.slug }}</span>
                                    <Badge v-if="fn.http && fn.public" variant="warning">public</Badge>
                                    <Badge v-else-if="fn.http" variant="outline"><Lock /> key</Badge>
                                    <Badge v-if="!fn.enabled" variant="outline">disabled</Badge>
                                    <Badge v-if="fn.build_error" variant="destructive">build error</Badge>
                                    <Badge v-if="reports[fn.slug]?.ok" variant="secondary">{{ reports[fn.slug]!.passed }} passed</Badge>
                                    <Badge v-else-if="reports[fn.slug]" variant="destructive">tests failed</Badge>
                                </div>
                                <p class="truncate text-xs text-muted-foreground">{{ fn.description || 'No description' }}</p>
                                <div v-if="fn.http || fn.hooks?.length || fn.schedules?.length" class="flex flex-wrap items-center gap-1" aria-label="Triggers">
                                    <span
                                        v-if="fn.http"
                                        class="inline-flex max-w-full items-center gap-1 rounded border bg-surface-2 px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground"
                                    >
                                        <Globe class="size-3 shrink-0 text-brand-text" />
                                        <span class="truncate">/functions/v1/{{ project.ref }}/{{ fn.slug }}</span>
                                    </span>
                                    <span
                                        v-for="h in hookChips(fn).shown"
                                        :key="`${h.table}-${h.event}`"
                                        class="inline-flex items-center gap-1 rounded border bg-surface-2 px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground"
                                        :title="eventLabel(h.event)"
                                    >
                                        <Zap class="size-3 shrink-0 text-brand-text" />
                                        {{ h.table === '*' ? 'every table' : h.table }} · {{ h.event }}
                                    </span>
                                    <span v-if="hookChips(fn).more" class="text-[11px] text-muted-foreground">+{{ hookChips(fn).more }} more</span>
                                    <span
                                        v-for="cron in fn.schedules ?? []"
                                        :key="cron"
                                        class="inline-flex items-center gap-1 rounded border bg-surface-2 px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground"
                                        :title="scheduleTitle(fn, cron)"
                                    >
                                        <Clock class="size-3 shrink-0 text-brand-text" />
                                        {{ cron }}
                                    </span>
                                </div>
                            </div>
                            <div class="flex shrink-0 items-center gap-4 text-xs text-muted-foreground">
                                <span class="font-mono">v{{ fn.version }}</span>
                                <span>updated {{ timeAgo(fn.updated_at) }}</span>
                                <ArrowRight class="size-4 text-subtle-foreground group-hover:text-foreground" />
                            </div>
                        </Link>
                    </li>
                </ul>

                <div v-if="jobs?.length || schedules?.length" class="mt-3">
                    <JobsList :initial="jobs ?? []" :function-url="editUrl" :active="true" />
                </div>

                <section aria-labelledby="hooks-heading" class="mt-3 flex flex-col gap-2">
                    <div class="flex items-baseline justify-between gap-2">
                        <h2 id="hooks-heading" class="text-sm font-medium">Hooks by table</h2>
                        <span class="text-xs text-muted-foreground">Before · after (same transaction) · on (after commit)</span>
                    </div>
                    <HooksByTable :tables="tables ?? undefined" />
                </section>
            </section>

        </div>

        <!-- New function -->
        <Dialog v-model:open="createOpen">
            <DialogContent class="max-h-[92vh] overflow-y-auto sm:max-w-2xl">
                <form novalidate class="flex flex-col gap-4" @submit.prevent="create">
                    <DialogHeader>
                        <DialogTitle>New function</DialogTitle>
                        <DialogDescription>
                            {{
                                kind === null
                                    ? 'What should start it? You can add more triggers in the editor later.'
                                    : kind === 'http'
                                      ? 'An HTTP endpoint answers every method at its URL.'
                                      : kind === 'hook'
                                        ? 'A table hook runs on every write to a table.'
                                        : 'A background job runs work queued with ctx.Queue, and on its schedules.'
                            }}
                        </DialogDescription>
                    </DialogHeader>

                    <div role="radiogroup" aria-label="Trigger" class="grid gap-2 sm:grid-cols-3">
                        <button
                            v-for="k in (['http', 'hook', 'job'] as const)"
                            :key="k"
                            type="button"
                            role="radio"
                            :aria-checked="kind === k"
                            :class="
                                cn(
                                    'flex min-w-0 items-start gap-3 rounded-lg border bg-surface-2 p-3 text-left hover:border-border-strong',
                                    kind === k && 'border-brand/60 bg-brand/5',
                                )
                            "
                            @click="choose(k)"
                        >
                            <component :is="KINDS[k].icon" class="mt-0.5 size-4 shrink-0 text-brand-text" />
                            <span class="flex min-w-0 flex-col gap-0.5">
                                <span class="text-sm font-medium">{{ KINDS[k].name }}</span>
                                <span class="text-xs wrap-anywhere text-muted-foreground">{{ KINDS[k].description.replace('{ref}', project.ref) }}</span>
                            </span>
                        </button>
                    </div>

                    <template v-if="kind === 'http'">
                        <fieldset class="grid gap-2 sm:grid-cols-2">
                            <legend class="mb-1.5 text-xs font-medium text-muted-foreground">Template</legend>
                            <label
                                v-for="t in functionTemplates"
                                :key="t.key"
                                :class="
                                    cn(
                                        'flex min-w-0 cursor-pointer flex-col gap-1 rounded-lg border bg-surface-2 p-3 hover:border-border-strong',
                                        template.key === t.key && 'border-brand/60 bg-brand/5',
                                    )
                                "
                            >
                                <input v-model="template" type="radio" name="template" :value="t" class="sr-only" />
                                <span class="text-sm font-medium">{{ t.name }}</span>
                                <span class="text-xs wrap-anywhere text-muted-foreground">{{ t.description }}</span>
                            </label>
                        </fieldset>
                    </template>

                    <template v-if="kind === 'hook'">
                        <div class="grid gap-3 sm:grid-cols-2">
                            <Field label="Table" for="fn-table">
                                <Select v-model="hookTable">
                                    <SelectTrigger id="fn-table" class="w-full font-mono text-xs">
                                        <SelectValue placeholder="Choose a table" />
                                    </SelectTrigger>
                                    <SelectContent>
                                        <SelectItem value="*">* (every table)</SelectItem>
                                        <SelectItem v-for="t in tables ?? []" :key="t" :value="t" class="font-mono text-xs">{{ t }}</SelectItem>
                                    </SelectContent>
                                </Select>
                            </Field>
                            <Field label="When" for="fn-event">
                                <Select v-model="hookEvent">
                                    <SelectTrigger id="fn-event" class="w-full">
                                        <SelectValue />
                                    </SelectTrigger>
                                    <SelectContent>
                                        <SelectItem v-for="e in HOOK_EVENTS" :key="e" :value="e">
                                            {{ eventLabel(e) }}
                                            <span class="ml-1 font-mono text-[11px] text-muted-foreground">{{ e }}</span>
                                        </SelectItem>
                                    </SelectContent>
                                </Select>
                            </Field>
                        </div>
                        <p class="-mt-1 text-xs text-muted-foreground">{{ hookHint }}</p>
                    </template>

                    <Field
                        v-if="kind === 'job'"
                        label="Schedule"
                        for="fn-schedule"
                        optional
                        :error="scheduleHint?.error"
                        :hint="
                            scheduleHint?.next
                                ? `${scheduleHint.description ?? 'Cron in UTC'} · next ${formatUTC(scheduleHint.next)}`
                                : 'Cron in UTC, e.g. */15 * * * * or @daily. Leave empty for queued jobs only.'
                        "
                    >
                        <Input id="fn-schedule" v-model="schedule" placeholder="0 * * * *" autocomplete="off" spellcheck="false" class="font-mono text-xs" />
                    </Field>

                    <template v-if="kind">
                        <div class="grid gap-3 sm:grid-cols-2">
                            <Field
                                label="Slug"
                                for="fn-slug"
                                :hint="slug && slugValid && kind === 'http' ? `Served at /functions/v1/${project.ref}/${slug}` : 'Lowercase letters, digits, dashes and underscores.'"
                            >
                                <Input
                                    id="fn-slug"
                                    v-model="slug"
                                    placeholder="hello-world"
                                    autocomplete="off"
                                    spellcheck="false"
                                    class="font-mono text-xs"
                                    :aria-invalid="!!slug && !slugValid"
                                    @input="slug = slug.toLowerCase().replace(/\s+/g, '-')"
                                />
                            </Field>
                            <Field label="Description" for="fn-description" optional>
                                <Input
                                    id="fn-description"
                                    v-model="description"
                                    :placeholder="kind === 'http' ? template.description : ''"
                                />
                            </Field>
                        </div>
                        <details v-if="kind === 'hook'" class="group rounded-lg border bg-surface-2">
                            <summary class="cursor-pointer px-3 py-2 text-xs text-muted-foreground hover:text-foreground">
                                Starter code for {{ hookEvent }}
                            </summary>
                            <CodeBlock :code="hookSource" language="go" bare class="rounded-none border-0 border-t [&_pre]:max-h-64" />
                        </details>
                    </template>

                    <p v-if="createError" class="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-destructive" role="alert">
                        {{ createError }}
                    </p>

                    <DialogFooter>
                        <Button type="button" variant="outline" @click="createOpen = false">Cancel</Button>
                        <Button type="submit" :disabled="creating">
                            <Loader2 v-if="creating" class="animate-spin" /> Create and open editor
                        </Button>
                    </DialogFooter>
                </form>
            </DialogContent>
        </Dialog>
    </ProjectLayout>
</template>
