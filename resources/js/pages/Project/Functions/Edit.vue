<script setup lang="ts">
import { router, usePage } from '@inertiajs/vue3';
import {
    AlertCircle,
    ChevronLeft,
    Copy,
    CornerDownRight,
    Loader2,
    MoreHorizontal,
    Rocket,
    Trash2,
} from '@lucide/vue';
import { computed, onBeforeUnmount, ref } from 'vue';
import { toast } from 'vue-sonner';
import CodeEditor from '@/components/CodeEditor.vue';
import HooksEditor from '@/components/functions/HooksEditor.vue';
import JobsPanel from '@/components/functions/JobsPanel.vue';
import LogsPanel from '@/components/functions/LogsPanel.vue';
import { errorPosition, starterTests } from '@/components/functions/templates';
import TestPanel from '@/components/functions/TestPanel.vue';
import TestsPanel from '@/components/functions/TestsPanel.vue';
import Markdown from '@/components/Markdown.vue';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Switch } from '@/components/ui/switch';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { useApi } from '@/composables/useApi';
import { confirm } from '@/composables/useConfirm';
import { useCopy } from '@/composables/useCopy';
import ProjectLayout from '@/layouts/ProjectLayout.vue';
import { timeAgo } from '@/lib/format';
import { cn } from '@/lib/utils';
import type { FunctionHook, FunctionJob, FunctionLog, ProjectProps, TestReport, TidepoolFunction } from '@/types';

const props = defineProps<{ function: TidepoolFunction; logs: FunctionLog[]; jobs: FunctionJob[]; tables: string[]; sdk: string }>();

const page = usePage<ProjectProps>();
const project = computed(() => page.props.project);
const api = useApi();
const { copy } = useCopy();
const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform);
const modKey = isMac ? '⌘' : 'Ctrl';

const fn = ref<TidepoolFunction>({ ...props.function });

interface Draft {
    source: string;
    tests: string;
    description: string;
    http: boolean;
    public: boolean;
    enabled: boolean;
    hooks: FunctionHook[];
    schedules: string[];
}

function draftOf(f: TidepoolFunction): Draft {
    return {
        source: f.source,
        tests: f.tests,
        description: f.description ?? '',
        http: f.http,
        public: f.public,
        enabled: f.enabled,
        hooks: (f.hooks ?? []).map((h) => ({ ...h })),
        schedules: [...(f.schedules ?? [])],
    };
}

const draft = ref<Draft>(draftOf(fn.value));
const saved = ref(JSON.stringify(draft.value));
const dirty = computed(() => JSON.stringify(draft.value) !== saved.value);
const hasHookFunc = computed(() => /func\s+Hook\s*\(/.test(draft.value.source));
const hasJobFunc = computed(() => /func\s+Job\s*\(/.test(draft.value.source));
const endpoint = computed(() => `${project.value.api_url}/functions/v1/${project.value.ref}/${fn.value.slug}`);

// ---- Saving ----------------------------------------------------------------

const editor = ref<InstanceType<typeof CodeEditor>>();
const saving = ref(false);
const buildError = computed(() => fn.value.build_error);
const errorPos = computed(() => errorPosition(buildError.value));

function goToError() {
    if (errorPos.value) editor.value?.selectLine(errorPos.value.line);
}

const testReport = ref<TestReport | null>(null);
/** The last save was refused because its tests failed. */
const testsBlocked = ref(false);

async function save(skipTests = false) {
    if (saving.value) return;
    saving.value = true;
    const body = { ...draft.value };
    const res = await api.patch<TidepoolFunction>(`/functions/${encodeURIComponent(fn.value.slug)}`, { ...body, skip_tests: skipTests });
    saving.value = false;
    if (res.error?.code === 'tests_failed') {
        testReport.value = (res.error.body as { error: { report: TestReport } }).error.report;
        testsBlocked.value = true;
        panel.value = 'tests';
        toast.error('Not deployed: the tests failed', { position: 'top-center' }); // off the results
        return;
    }
    if (res.error) {
        toast.error('Could not save the function', { description: res.error.message });
        return;
    }
    fn.value = res.data;
    saved.value = JSON.stringify(body);
    testsBlocked.value = false;
    if (!testReport.value?.ok) testReport.value = null;
    if (res.data.build_error) {
        toast.error(`Saved v${res.data.version} with a build error`, { description: 'The function does not run until it builds.' });
        goToError();
    } else {
        toast.success(`Deployed v${res.data.version}`, { description: 'Live now; no restart needed.' });
    }
}

// ---- Danger ------------------------------------------------------------------

let leaving = false;

async function destroy() {
    const ok = await confirm({
        title: `Delete ${fn.value.slug}?`,
        description: 'The endpoint stops answering, its hooks stop running and its logs are deleted. This cannot be undone.',
        confirmText: 'Delete function',
        destructive: true,
        typeToConfirm: fn.value.slug,
    });
    if (!ok) return;
    const res = await api.del(`/functions/${encodeURIComponent(fn.value.slug)}`);
    if (res.error) return toast.error('Could not delete the function', { description: res.error.message });
    toast.success(`Deleted ${fn.value.slug}`);
    leaving = true;
    router.visit(`/project/${project.value.ref}/functions`);
}

// ---- Unsaved changes guard ---------------------------------------------------

const stopGuard = router.on('before', (event) => {
    if (leaving || !dirty.value) return;
    if (event.detail.visit.method !== 'get') return;
    if (!window.confirm('You have unsaved changes to this function. Leave without saving?')) event.preventDefault();
});
function beforeUnload(e: BeforeUnloadEvent) {
    if (dirty.value && !leaving) e.preventDefault();
}
window.addEventListener('beforeunload', beforeUnload);
onBeforeUnmount(() => {
    stopGuard();
    window.removeEventListener('beforeunload', beforeUnload);
});

// ---- Right panel -------------------------------------------------------------

type Panel = 'test' | 'tests' | 'hooks' | 'jobs' | 'logs' | 'sdk';

function initialPanel(f: TidepoolFunction): Panel {
    if (f.http) return 'test';
    if (!f.hooks?.length && (f.schedules?.length || /func\s+Job\s*\(/.test(f.source))) return 'jobs';
    return 'hooks';
}

const panel = ref<Panel>(initialPanel(props.function));
const logsPanel = ref<InstanceType<typeof LogsPanel>>();
</script>

<template>
    <ProjectLayout :title="fn.slug" flush>
        <!-- Header -->
        <div class="flex shrink-0 flex-wrap items-center gap-x-4 gap-y-2 border-b bg-surface px-3 py-2">
            <div class="flex min-w-0 items-center gap-2">
                <Button variant="ghost" size="icon-sm" as-child>
                    <Link :href="`/project/${project.ref}/functions`" aria-label="Back to functions"><ChevronLeft /></Link>
                </Button>
                <h1 class="truncate font-mono text-sm font-medium">{{ fn.slug }}</h1>
                <Badge variant="secondary" class="font-mono">v{{ fn.version }}</Badge>
                <Badge v-if="dirty" variant="warning">unsaved</Badge>
                <Badge v-else-if="buildError" variant="destructive">build error</Badge>
                <Badge v-else-if="fn.enabled">deployed</Badge>
                <Badge v-else variant="outline">disabled</Badge>
                <span class="hidden text-xs text-muted-foreground xl:inline">saved {{ timeAgo(fn.updated_at) }}</span>
            </div>

            <div class="ml-auto flex flex-wrap items-center gap-x-4 gap-y-2">
                <label class="flex items-center gap-2 text-xs text-muted-foreground">
                    <Switch v-model="draft.http" aria-label="Serve HTTP" />
                    HTTP
                </label>
                <Tooltip>
                    <TooltipTrigger as-child>
                        <label :class="cn('flex items-center gap-2 text-xs text-muted-foreground', !draft.http && 'opacity-50')">
                            <Switch v-model="draft.public" :disabled="!draft.http" aria-label="Public" />
                            Public
                        </label>
                    </TooltipTrigger>
                    <TooltipContent>{{
                        draft.http
                            ? 'Public functions answer without an API key'
                            : 'Only HTTP functions can be public. Turn on HTTP first.'
                    }}</TooltipContent>
                </Tooltip>
                <label class="flex items-center gap-2 text-xs text-muted-foreground">
                    <Switch v-model="draft.enabled" aria-label="Enabled" />
                    Enabled
                </label>

                <div class="flex items-center gap-1.5">
                    <DropdownMenu>
                        <DropdownMenuTrigger as-child>
                            <Button variant="ghost" size="icon-sm" aria-label="More actions"><MoreHorizontal /></Button>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent align="end">
                            <DropdownMenuItem :disabled="!fn.http" @select="copy(endpoint, 'Endpoint URL copied')">
                                <Copy /> Copy endpoint URL
                            </DropdownMenuItem>
                            <DropdownMenuItem @select="copy(draft.source, 'Source copied')"><Copy /> Copy source</DropdownMenuItem>
                            <DropdownMenuSeparator />
                            <DropdownMenuItem class="text-destructive" @select="destroy">
                                <Trash2 class="text-destructive" /> Delete function
                            </DropdownMenuItem>
                        </DropdownMenuContent>
                    </DropdownMenu>
                    <Button :disabled="saving || !dirty" @click="save()">
                        <Loader2 v-if="saving" class="animate-spin" /><Rocket v-else />
                        Save and deploy
                        <kbd class="hidden font-mono text-[10px] opacity-70 sm:inline">{{ modKey }}S</kbd>
                    </Button>
                </div>
            </div>
        </div>

        <div class="flex min-h-0 flex-1 flex-col lg:flex-row">
            <!-- Editor -->
            <div class="flex min-h-[420px] min-w-0 flex-1 flex-col">
                <div class="flex h-9 shrink-0 items-center gap-2 border-b px-3">
                    <label for="fn-description" class="sr-only">Description</label>
                    <input
                        id="fn-description"
                        v-model="draft.description"
                        placeholder="Describe what this function does (shown to agents over MCP)"
                        class="h-7 min-w-0 flex-1 bg-transparent text-xs text-foreground outline-none placeholder:text-subtle-foreground"
                    />
                    <span class="hidden font-mono text-[11px] text-subtle-foreground sm:inline">main.go</span>
                </div>
                <div class="min-h-0 flex-1">
                    <CodeEditor ref="editor" v-model="draft.source" language="go" label="Function source" @save="save()" />
                </div>
                <div
                    v-if="buildError"
                    class="flex shrink-0 items-start gap-2 border-t border-destructive/30 bg-destructive/5 px-4 py-3"
                    role="alert"
                >
                    <AlertCircle class="mt-0.5 size-4 shrink-0 text-destructive" />
                    <div class="flex min-w-0 flex-1 flex-col gap-1">
                        <p class="text-xs font-medium text-foreground">
                            Build error<template v-if="errorPos"> on line {{ errorPos.line }}</template>
                            <span class="font-normal text-muted-foreground"> · the function does not run until it builds</span>
                        </p>
                        <pre class="font-mono text-xs break-words whitespace-pre-wrap text-destructive">{{ buildError }}</pre>
                    </div>
                    <Button v-if="errorPos" variant="outline" size="xs" @click="goToError">
                        <CornerDownRight /> Go to line
                    </Button>
                </div>
            </div>

            <!-- Side panel -->
            <aside class="flex h-[560px] shrink-0 flex-col border-t bg-surface lg:h-auto lg:w-[440px] lg:border-t-0 lg:border-l xl:w-[480px]">
                <Tabs v-model="panel" class="shrink-0 gap-0">
                    <div class="flex h-10 items-center border-b px-2">
                        <TabsList class="w-full">
                            <TabsTrigger value="test">Try</TabsTrigger>
                            <TabsTrigger value="tests">Tests</TabsTrigger>
                            <TabsTrigger value="hooks">
                                Hooks
                                <span v-if="draft.hooks.length" class="rounded bg-secondary px-1 font-mono text-[10px]">{{ draft.hooks.length }}</span>
                            </TabsTrigger>
                            <TabsTrigger value="jobs">
                                Jobs
                                <span v-if="draft.schedules.length" class="rounded bg-secondary px-1 font-mono text-[10px]">{{ draft.schedules.length }}</span>
                            </TabsTrigger>
                            <TabsTrigger value="logs">Logs</TabsTrigger>
                            <TabsTrigger value="sdk">SDK</TabsTrigger>
                        </TabsList>
                    </div>
                </Tabs>
                <div class="min-h-0 flex-1">
                    <div v-show="panel === 'test'" class="h-full overflow-y-auto">
                        <TestPanel
                            :slug="fn.slug"
                            :project="project"
                            :http="fn.http"
                            :is-public="fn.public"
                            :dirty="dirty"
                            @invoked="logsPanel?.refresh()"
                        />
                    </div>
                    <div v-show="panel === 'tests'" class="h-full">
                        <TestsPanel
                            v-model="draft.tests"
                            v-model:report="testReport"
                            v-model:blocked="testsBlocked"
                            :slug="fn.slug"
                            :draft="draft"
                            :starter="starterTests(draft)"
                            :saving="saving"
                            @save="save()"
                            @deploy-anyway="save(true)"
                        />
                    </div>
                    <div v-show="panel === 'hooks'" class="h-full overflow-y-auto">
                        <HooksEditor v-model="draft.hooks" :tables="tables ?? []" :has-hook-func="hasHookFunc" />
                    </div>
                    <div v-show="panel === 'jobs'" class="h-full overflow-y-auto">
                        <JobsPanel
                            v-model:schedules="draft.schedules"
                            :slug="fn.slug"
                            :jobs="jobs ?? []"
                            :has-job-func="hasJobFunc"
                            :enabled="draft.enabled"
                            :dirty="dirty"
                            :active="panel === 'jobs'"
                            @invoked="logsPanel?.refresh()"
                        />
                    </div>
                    <div v-show="panel === 'logs'" class="h-full">
                        <LogsPanel ref="logsPanel" :slug="fn.slug" :initial="logs ?? []" :active="panel === 'logs'" />
                    </div>
                    <div v-show="panel === 'sdk'" class="h-full overflow-y-auto px-5 py-4">
                        <Markdown :source="sdk || '_The SDK reference is not available._'" class="text-[13px] leading-6 [&_h1]:text-xl [&_h2]:mt-8 [&_h2]:pt-6 [&_h2]:text-base [&_pre]:text-[11.5px]" />
                    </div>
                </div>
            </aside>
        </div>
    </ProjectLayout>
</template>
