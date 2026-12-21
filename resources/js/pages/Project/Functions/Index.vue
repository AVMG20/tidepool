<script setup lang="ts">
import { router, usePage } from '@inertiajs/vue3';
import {
    AlertTriangle,
    ArrowRight,
    Code2,
    Globe,
    KeyRound,
    Loader2,
    Lock,
    Plus,
    Trash2,
    Webhook,
} from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import { toast } from 'vue-sonner';
import EmptyState from '@/components/EmptyState.vue';
import Field from '@/components/Field.vue';
import { functionTemplates, hooksFor, type FunctionTemplate } from '@/components/functions/templates';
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
import { confirm } from '@/composables/useConfirm';
import ProjectLayout from '@/layouts/ProjectLayout.vue';
import { timeAgo } from '@/lib/format';
import { cn } from '@/lib/utils';
import type { ProjectProps, Secret, Table, TidepoolFunction } from '@/types';

const props = defineProps<{ functions: TidepoolFunction[]; secrets: Secret[] }>();

const page = usePage<ProjectProps>();
const project = computed(() => page.props.project);
const api = useApi();
const editUrl = (slug: string) => `/project/${project.value.ref}/functions/${slug}`;

function hookSummary(fn: TidepoolFunction) {
    const hooks = fn.hooks ?? [];
    if (!hooks.length) return '';
    const first = hooks[0]!;
    const label = `${first.event.replace('_', ' ')} on ${first.table === '*' ? 'every table' : first.table}`;
    return hooks.length > 1 ? `${label} +${hooks.length - 1}` : label;
}

// ---- Create ---------------------------------------------------------------

const createOpen = ref(false);
const template = ref<FunctionTemplate>(functionTemplates[0]!);
const slug = ref('');
const description = ref('');
const hookTable = ref('');
const tables = ref<string[] | null>(null);
const creating = ref(false);
const createError = ref<string | null>(null);

const slugValid = computed(() => /^[a-z0-9][a-z0-9_-]{0,62}$/.test(slug.value));

function openCreate(t: FunctionTemplate = functionTemplates[0]!) {
    template.value = t;
    slug.value = '';
    description.value = '';
    createError.value = null;
    createOpen.value = true;
}

watch(createOpen, async (open) => {
    if (!open || tables.value) return;
    const res = await api.get<Table[]>('/tables');
    tables.value = res.error ? [] : res.data.filter((t) => t.type !== 'view').map((t) => t.name);
    if (!hookTable.value) hookTable.value = tables.value[0] ?? '*';
});

async function create() {
    if (!slugValid.value) {
        createError.value = 'Use 1-63 lowercase letters, digits, dashes or underscores, starting with a letter or digit.';
        return;
    }
    creating.value = true;
    createError.value = null;
    const t = template.value;
    const res = await api.post<TidepoolFunction>('/functions', {
        slug: slug.value,
        description: description.value.trim() || t.description,
        source: t.source,
        http: t.http,
        public: t.public,
        hooks: hooksFor(t, hookTable.value || '*'),
    });
    creating.value = false;
    if (res.error) {
        createError.value = res.error.message;
        return;
    }
    createOpen.value = false;
    toast.success(`Created ${res.data.slug}`);
    router.visit(editUrl(res.data.slug));
}

// ---- Secrets --------------------------------------------------------------

const secrets = ref<Secret[]>([...(props.secrets ?? [])]);
const secretName = ref('');
const secretValue = ref('');
const savingSecret = ref(false);
const secretNameValid = computed(() => /^[A-Za-z_][A-Za-z0-9_]{0,127}$/.test(secretName.value));

async function saveSecret() {
    if (!secretNameValid.value || !secretValue.value) return;
    savingSecret.value = true;
    const name = secretName.value;
    const res = await api.put<Secret>(`/secrets/${encodeURIComponent(name)}`, { value: secretValue.value });
    savingSecret.value = false;
    if (res.error) return toast.error('Could not save the secret', { description: res.error.message });
    const existing = secrets.value.findIndex((s) => s.name === name);
    const row: Secret = { name, created_at: res.data?.created_at ?? new Date().toISOString() };
    if (existing >= 0) secrets.value[existing] = row;
    else secrets.value = [...secrets.value, row].sort((a, b) => a.name.localeCompare(b.name));
    toast.success(existing >= 0 ? `Updated ${name}` : `Added ${name}`);
    secretName.value = '';
    secretValue.value = '';
}

function editSecret(s: Secret) {
    secretName.value = s.name;
    secretValue.value = '';
    document.getElementById('secret-value')?.focus();
}

async function deleteSecret(s: Secret) {
    const ok = await confirm({
        title: `Delete ${s.name}?`,
        description: 'Functions that read it with ctx.Env will get an empty string from now on.',
        confirmText: 'Delete secret',
        destructive: true,
    });
    if (!ok) return;
    const res = await api.del(`/secrets/${encodeURIComponent(s.name)}`);
    if (res.error) return toast.error('Could not delete the secret', { description: res.error.message });
    secrets.value = secrets.value.filter((x) => x.name !== s.name);
    toast.success(`Deleted ${s.name}`);
}
</script>

<template>
    <ProjectLayout title="Functions" width="wide">
        <PageHeader
            title="Functions"
            description="Go code that runs as HTTP endpoints and as hooks on row writes. Saving deploys instantly; there is no build step."
        >
            <Button @click="openCreate()"><Plus /> New function</Button>
        </PageHeader>

        <div class="grid gap-6 xl:grid-cols-[minmax(0,1fr)_380px]">
            <!-- Functions -->
            <section aria-labelledby="fn-heading" class="flex min-w-0 flex-col gap-3">
                <h2 id="fn-heading" class="sr-only">Your functions</h2>

                <EmptyState
                    v-if="!functions.length"
                    :icon="Code2"
                    title="No functions yet"
                    description="Start from a template. Business rules belong in hooks: they run on every write, whether it comes from REST, MCP or the dashboard."
                >
                    <div class="mt-2 grid w-full max-w-2xl gap-2 text-left sm:grid-cols-3">
                        <button
                            v-for="t in functionTemplates.slice(0, 3)"
                            :key="t.key"
                            type="button"
                            class="flex flex-col gap-1 rounded-lg border bg-card p-3 hover:border-border-strong hover:bg-accent/40"
                            @click="openCreate(t)"
                        >
                            <span class="text-sm font-medium">{{ t.name }}</span>
                            <span class="text-xs text-muted-foreground">{{ t.description }}</span>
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
                                    <Badge v-if="fn.http" variant="info"><Globe /> HTTP</Badge>
                                    <Badge v-if="fn.http && fn.public" variant="warning">public</Badge>
                                    <Badge v-else-if="fn.http" variant="outline"><Lock /> key</Badge>
                                    <Badge v-if="fn.hooks?.length" variant="secondary"><Webhook /> {{ fn.hooks.length }} hook{{ fn.hooks.length === 1 ? '' : 's' }}</Badge>
                                    <Badge v-if="!fn.enabled" variant="outline">disabled</Badge>
                                    <Badge v-if="fn.build_error" variant="destructive">build error</Badge>
                                </div>
                                <p class="truncate text-xs text-muted-foreground">
                                    {{ fn.description || 'No description' }}
                                    <template v-if="hookSummary(fn)"> · {{ hookSummary(fn) }}</template>
                                </p>
                            </div>
                            <div class="flex shrink-0 items-center gap-4 text-xs text-muted-foreground">
                                <span class="font-mono">v{{ fn.version }}</span>
                                <span>updated {{ timeAgo(fn.updated_at) }}</span>
                                <ArrowRight class="size-4 text-subtle-foreground group-hover:text-foreground" />
                            </div>
                        </Link>
                    </li>
                </ul>
            </section>

            <!-- Secrets -->
            <section aria-labelledby="secrets-heading" class="flex flex-col gap-3">
                <div class="flex flex-col gap-4 rounded-lg border bg-card p-4">
                    <div class="flex items-start gap-3">
                        <div class="flex size-8 shrink-0 items-center justify-center rounded-md border bg-surface-2 text-muted-foreground">
                            <KeyRound class="size-4" />
                        </div>
                        <div class="min-w-0">
                            <h2 id="secrets-heading" class="text-sm font-medium">Secrets</h2>
                            <p class="text-xs text-muted-foreground">
                                Environment values for every function in this project. Read them with
                                <code class="rounded border bg-muted px-1 font-mono text-[11px]">ctx.Env("NAME")</code>. Values are
                                write-only: they are never shown again after saving.
                            </p>
                        </div>
                    </div>

                    <form class="flex flex-col gap-2" @submit.prevent="saveSecret">
                        <div class="grid grid-cols-2 gap-2">
                            <Field label="Name" for="secret-name">
                                <Input
                                    id="secret-name"
                                    v-model="secretName"
                                    placeholder="STRIPE_KEY"
                                    autocomplete="off"
                                    spellcheck="false"
                                    class="font-mono text-xs"
                                    :aria-invalid="!!secretName && !secretNameValid"
                                />
                            </Field>
                            <Field label="Value" for="secret-value">
                                <Input
                                    id="secret-value"
                                    v-model="secretValue"
                                    type="password"
                                    placeholder="••••••••"
                                    autocomplete="new-password"
                                    class="font-mono text-xs"
                                />
                            </Field>
                        </div>
                        <p v-if="secretName && !secretNameValid" class="text-xs text-destructive">
                            Use letters, digits and underscores, starting with a letter or underscore.
                        </p>
                        <Button
                            type="submit"
                            variant="outline"
                            size="sm"
                            class="self-end"
                            :disabled="!secretNameValid || !secretValue || savingSecret"
                        >
                            <Loader2 v-if="savingSecret" class="animate-spin" />
                            {{ secrets.some((s) => s.name === secretName) ? 'Update secret' : 'Add secret' }}
                        </Button>
                    </form>

                    <ul v-if="secrets.length" class="divide-y rounded-md border">
                        <li v-for="s in secrets" :key="s.name" class="group flex items-center gap-2 px-3 py-2">
                            <button
                                type="button"
                                class="min-w-0 flex-1 truncate text-left font-mono text-xs text-foreground hover:text-brand-text"
                                :title="`Replace the value of ${s.name}`"
                                @click="editSecret(s)"
                            >
                                {{ s.name }}
                            </button>
                            <span class="shrink-0 text-[11px] text-muted-foreground">{{ timeAgo(s.created_at) }}</span>
                            <Button
                                variant="ghost"
                                size="icon-xs"
                                :aria-label="`Delete ${s.name}`"
                                class="hover:text-destructive"
                                @click="deleteSecret(s)"
                            >
                                <Trash2 />
                            </Button>
                        </li>
                    </ul>
                    <p v-else class="rounded-md border border-dashed px-3 py-4 text-center text-xs text-muted-foreground">
                        No secrets yet. Add API keys and webhook URLs here instead of hard-coding them.
                    </p>
                </div>
            </section>
        </div>

        <!-- New function -->
        <Dialog v-model:open="createOpen">
            <DialogContent class="sm:max-w-xl">
                <form class="flex flex-col gap-4" @submit.prevent="create">
                    <DialogHeader>
                        <DialogTitle>New function</DialogTitle>
                        <DialogDescription>Pick a starting point. You can change everything in the editor.</DialogDescription>
                    </DialogHeader>

                    <fieldset class="grid gap-2 sm:grid-cols-2">
                        <legend class="sr-only">Template</legend>
                        <label
                            v-for="t in functionTemplates"
                            :key="t.key"
                            :class="
                                cn(
                                    'flex cursor-pointer flex-col gap-1 rounded-lg border bg-surface-2 p-3 hover:border-border-strong',
                                    template.key === t.key && 'border-brand/60 bg-brand/5',
                                )
                            "
                        >
                            <input v-model="template" type="radio" name="template" :value="t" class="sr-only" />
                            <span class="flex items-center gap-1.5 text-sm font-medium">
                                <Globe v-if="t.http" class="size-3.5 text-info" />
                                <Webhook v-else class="size-3.5 text-warning" />
                                {{ t.name }}
                            </span>
                            <span class="text-xs text-muted-foreground">{{ t.description }}</span>
                        </label>
                    </fieldset>

                    <Field
                        label="Slug"
                        for="fn-slug"
                        :hint="slug && slugValid && template.http ? `Served at ${project.api_url}/functions/v1/${project.ref}/${slug}` : 'Lowercase letters, digits, dashes and underscores.'"
                    >
                        <Input
                            id="fn-slug"
                            v-model="slug"
                            placeholder="hello-world"
                            autocomplete="off"
                            spellcheck="false"
                            class="font-mono"
                            autofocus
                            @input="slug = slug.toLowerCase().replace(/\s+/g, '-')"
                        />
                    </Field>
                    <Field label="Description" for="fn-description" optional>
                        <Input id="fn-description" v-model="description" :placeholder="template.description" />
                    </Field>
                    <Field
                        v-if="template.hookEvent"
                        label="Table"
                        for="fn-table"
                        :hint="`Runs ${template.hookEvent.replace('_', ' ')} on this table. Add more hooks in the editor.`"
                    >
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

                    <p v-if="createError" class="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-destructive" role="alert">
                        {{ createError }}
                    </p>

                    <DialogFooter>
                        <Button type="button" variant="outline" @click="createOpen = false">Cancel</Button>
                        <Button type="submit" :disabled="creating || !slug">
                            <Loader2 v-if="creating" class="animate-spin" /> Create and open editor
                        </Button>
                    </DialogFooter>
                </form>
            </DialogContent>
        </Dialog>
    </ProjectLayout>
</template>
