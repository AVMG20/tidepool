<script setup lang="ts">
import { router } from '@inertiajs/vue3';
import { AlertTriangle, Code2, Link2, Loader2, Plus } from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import { toast } from 'vue-sonner';
import CodeBlock from '@/components/CodeBlock.vue';
import Field from '@/components/Field.vue';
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
import { cn } from '@/lib/utils';
import { HOOK_EVENTS, type HookEvent } from '@/types';
import {
    eventLabel,
    eventSummary,
    hookDescription,
    hookSlug,
    hookTemplate,
    parseEvent,
    PHASE_INFO,
    READ_INFO,
    READ_TEMPLATES,
    type ReadTemplate,
} from './templates';
import { useHooks } from './useHooks';

const props = defineProps<{
    table: string;
    /** Preselected event. When omitted the dialog shows an event picker. */
    event?: HookEvent | null;
}>();
const open = defineModel<boolean>('open', { required: true });

const hooks = useHooks();

const mode = ref<'new' | 'existing'>('new');
const event = ref<HookEvent>('before_insert');
const readTemplate = ref<ReadTemplate>('own');
const slug = ref('');
const description = ref('');
const existing = ref('');
const busy = ref(false);
const error = ref<string | null>(null);

const slugValid = computed(() => /^[a-z0-9][a-z0-9_-]{0,62}$/.test(slug.value));
const summary = computed(() => {
    const p = parseEvent(event.value)!;
    const when = p.op === 'select' ? READ_INFO.when : PHASE_INFO[p.phase].when;
    return `${when}. ${eventSummary(event.value)}`;
});
const isRead = computed(() => event.value === 'before_select');
const source = computed(() => hookTemplate(props.table, event.value, readTemplate.value));
const tableLabel = computed(() => (props.table === '*' ? 'every table' : props.table));

/** Functions not yet attached to this table + event. */
const candidates = computed(() =>
    hooks.functions.value.filter((fn) => !(fn.hooks ?? []).some((h) => h.table === props.table && h.event === event.value)),
);
const chosen = computed(() => hooks.functions.value.find((f) => f.slug === existing.value) ?? null);
const missingHookFunc = computed(() => !!chosen.value && !/func\s+Hook\s*\(/.test(chosen.value.source));

watch(
    open,
    (isOpen) => {
        if (!isOpen) return;
        void hooks.ensureLoaded();
        event.value = props.event ?? 'before_insert';
        mode.value = 'new';
        readTemplate.value = 'own';
        existing.value = '';
        error.value = null;
        slug.value = hookSlug(props.table, event.value);
        description.value = hookDescription(props.table, event.value);
    },
    { immediate: true },
);

watch(event, (e, before) => {
    // Keep the prefilled slug and description in step with the event unless the user edited them.
    if (before && slug.value === hookSlug(props.table, before)) slug.value = hookSlug(props.table, e);
    if (before && description.value === hookDescription(props.table, before)) description.value = hookDescription(props.table, e);
    if (existing.value && !candidates.value.some((f) => f.slug === existing.value)) existing.value = '';
});

async function submit() {
    error.value = null;
    if (mode.value === 'existing') {
        if (!chosen.value) {
            error.value = 'Pick a function to attach.';
            return;
        }
        busy.value = true;
        const ok = await hooks.attach(chosen.value, props.table, event.value);
        busy.value = false;
        if (ok) open.value = false;
        return;
    }

    if (!slugValid.value) {
        error.value = 'Use 1-63 lowercase letters, digits, dashes or underscores, starting with a letter or digit.';
        return;
    }
    busy.value = true;
    const res = await hooks.create({
        slug: slug.value,
        description: description.value.trim() || hookDescription(props.table, event.value),
        source: source.value,
        hooks: [{ table: props.table, event: event.value }],
    });
    busy.value = false;
    if (res.error || !res.fn) {
        error.value = res.error ?? 'Could not create the function.';
        return;
    }
    open.value = false;
    toast.success(`Created ${res.fn.slug}`, { description: 'Edit the Go code and save to deploy it.' });
    router.visit(hooks.editUrl(res.fn.slug));
}
</script>

<template>
    <Dialog v-model:open="open">
        <DialogContent class="max-h-[92vh] overflow-x-hidden overflow-y-auto grid-cols-[minmax(0,1fr)] sm:max-w-4xl [&>*]:min-w-0">
            <form novalidate class="flex flex-col gap-4" @submit.prevent="submit">
                <DialogHeader>
                    <DialogTitle>Add a hook to {{ tableLabel }}</DialogTitle>
                    <DialogDescription v-if="isRead">
                        A read hook is a Go function that decides which rows clients (the anon key and signed-in users)
                        can read, update, delete and receive over realtime.
                    </DialogDescription>
                    <DialogDescription v-else>
                        Hooks are Go functions that run on every write to the table, whether it comes from REST, MCP,
                        the dashboard or another function.
                    </DialogDescription>
                </DialogHeader>

                <Field v-if="!props.event" label="When" for="hook-event" :hint="summary">
                    <Select v-model="event">
                        <SelectTrigger id="hook-event" class="w-full">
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
                <p v-else class="rounded-md border bg-surface-2 px-3 py-2 text-xs text-muted-foreground">
                    <span class="font-mono text-foreground">{{ event }}</span> · {{ summary }}
                </p>

                <div role="radiogroup" aria-label="Function" class="grid grid-cols-2 gap-2">
                    <button
                        v-for="m in (['new', 'existing'] as const)"
                        :key="m"
                        type="button"
                        role="radio"
                        :aria-checked="mode === m"
                        :class="
                            cn(
                                'flex items-start gap-2.5 rounded-lg border bg-surface-2 p-3 text-left hover:border-border-strong',
                                mode === m && 'border-brand/60 bg-brand/5',
                            )
                        "
                        @click="mode = m"
                    >
                        <component :is="m === 'new' ? Plus : Link2" class="mt-0.5 size-4 shrink-0 text-muted-foreground" />
                        <span class="flex flex-col gap-0.5">
                            <span class="text-sm font-medium">{{ m === 'new' ? 'New function' : 'Existing function' }}</span>
                            <span class="text-xs text-muted-foreground">
                                {{ m === 'new' ? 'Start from a template for this event.' : 'Run a function you already wrote here too.' }}
                            </span>
                        </span>
                    </button>
                </div>

                <template v-if="mode === 'new'">
                    <div v-if="isRead" role="radiogroup" aria-label="Template" class="grid gap-2 sm:grid-cols-2">
                        <button
                            v-for="tpl in READ_TEMPLATES"
                            :key="tpl.id"
                            type="button"
                            role="radio"
                            :aria-checked="readTemplate === tpl.id"
                            :class="
                                cn(
                                    'flex flex-col gap-0.5 rounded-lg border bg-surface-2 px-3 py-2 text-left hover:border-border-strong',
                                    readTemplate === tpl.id && 'border-brand/60 bg-brand/5',
                                )
                            "
                            @click="readTemplate = tpl.id"
                        >
                            <span class="text-sm font-medium">{{ tpl.title }}</span>
                            <span class="text-xs text-muted-foreground">{{ tpl.description }}</span>
                        </button>
                    </div>
                    <div class="grid gap-3 sm:grid-cols-2">
                        <Field label="Slug" for="hook-slug" hint="Lowercase letters, digits, dashes and underscores.">
                            <Input
                                id="hook-slug"
                                v-model="slug"
                                autocomplete="off"
                                spellcheck="false"
                                class="font-mono text-xs"
                                :aria-invalid="!!slug && !slugValid"
                                @input="slug = slug.toLowerCase().replace(/\s+/g, '-')"
                            />
                        </Field>
                        <Field label="Description" for="hook-description" optional>
                            <Input id="hook-description" v-model="description" />
                        </Field>
                    </div>
                    <div class="flex flex-col gap-1.5">
                        <span class="text-xs font-medium text-muted-foreground">Starter code</span>
                        <CodeBlock :code="source" language="go" :title="`${slug || 'hook'}.go`" class="min-w-0 [&_pre]:max-h-[45vh]" />
                    </div>
                </template>

                <template v-else>
                    <Field label="Function" for="hook-existing">
                        <Select v-model="existing">
                            <SelectTrigger id="hook-existing" class="w-full font-mono text-xs">
                                <SelectValue :placeholder="candidates.length ? 'Choose a function' : 'No other functions yet'" />
                            </SelectTrigger>
                            <SelectContent>
                                <SelectItem v-for="fn in candidates" :key="fn.id" :value="fn.slug" class="font-mono text-xs">
                                    {{ fn.slug }}
                                </SelectItem>
                            </SelectContent>
                        </Select>
                    </Field>
                    <p
                        v-if="missingHookFunc"
                        class="flex items-start gap-2 rounded-md border border-warning/30 bg-warning/10 px-3 py-2 text-xs text-warning"
                    >
                        <AlertTriangle class="mt-0.5 size-3.5 shrink-0" />
                        <span>
                            {{ chosen?.slug }} has no <code class="font-mono">func Hook</code> yet, so it will save with a build
                            error until you add one in the editor.
                        </span>
                    </p>
                    <p v-if="hooks.loaded.value && !hooks.functions.value.length" class="text-xs text-muted-foreground">
                        This project has no functions yet. Create a new one instead.
                    </p>
                </template>

                <p
                    v-if="error"
                    class="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-destructive"
                    role="alert"
                >
                    {{ error }}
                </p>

                <DialogFooter>
                    <Button type="button" variant="outline" @click="open = false">Cancel</Button>
                    <Button type="submit" :disabled="busy">
                        <Loader2 v-if="busy" class="animate-spin" />
                        <Code2 v-else-if="mode === 'new'" />
                        {{ mode === 'new' ? 'Create and open editor' : 'Attach hook' }}
                    </Button>
                </DialogFooter>
            </form>
        </DialogContent>
    </Dialog>
</template>
