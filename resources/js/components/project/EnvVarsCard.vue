<script setup lang="ts">
import { KeyRound, Loader2, Trash2 } from '@lucide/vue';
import { computed, ref } from 'vue';
import { toast } from 'vue-sonner';
import Field from '@/components/Field.vue';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { useApi } from '@/composables/useApi';
import { confirm } from '@/composables/useConfirm';
import { timeAgo } from '@/lib/format';
import type { Secret } from '@/types';

/** The project's environment variables (secrets), read in functions with ctx.Env. */
const props = defineProps<{ initial: Secret[] }>();

const api = useApi();
const secrets = ref<Secret[]>([...(props.initial ?? [])]);
const name = ref('');
const value = ref('');
const saving = ref(false);
const nameValid = computed(() => /^[A-Za-z_][A-Za-z0-9_]{0,127}$/.test(name.value));

async function save() {
    if (!nameValid.value) {
        toast.error('Names use letters, digits and underscores', { description: 'For example OPENAI_API_KEY.' });
        return;
    }
    if (!value.value) {
        toast.error('Enter a value');
        return;
    }
    saving.value = true;
    const key = name.value;
    const res = await api.put<Secret>(`/secrets/${encodeURIComponent(key)}`, { value: value.value });
    saving.value = false;
    if (res.error) return toast.error('Could not save the variable', { description: res.error.message });
    const existing = secrets.value.findIndex((s) => s.name === key);
    const row: Secret = { name: key, created_at: res.data?.created_at ?? new Date().toISOString() };
    if (existing >= 0) secrets.value[existing] = row;
    else secrets.value = [...secrets.value, row].sort((a, b) => a.name.localeCompare(b.name));
    toast.success(existing >= 0 ? `Updated ${key}` : `Added ${key}`);
    name.value = '';
    value.value = '';
}

function edit(s: Secret) {
    name.value = s.name;
    value.value = '';
    document.getElementById('env-value')?.focus();
}

async function remove(s: Secret) {
    const ok = await confirm({
        title: `Delete ${s.name}?`,
        description: 'Functions that read it with ctx.Env will get an empty string from now on.',
        confirmText: 'Delete variable',
        destructive: true,
    });
    if (!ok) return;
    const res = await api.del(`/secrets/${encodeURIComponent(s.name)}`);
    if (res.error) return toast.error('Could not delete the variable', { description: res.error.message });
    secrets.value = secrets.value.filter((x) => x.name !== s.name);
    toast.success(`Deleted ${s.name}`);
}
</script>

<template>
    <section
        id="env"
        aria-labelledby="env-heading"
        class="flex scroll-mt-6 flex-col gap-4 rounded-lg border bg-card p-4"
    >
        <div class="flex items-start gap-3">
            <div
                class="flex size-8 shrink-0 items-center justify-center rounded-md border bg-surface-2 text-muted-foreground"
            >
                <KeyRound class="size-4" />
            </div>
            <div class="min-w-0">
                <h2 id="env-heading" class="text-sm font-medium">Environment variables</h2>
                <p class="text-xs text-muted-foreground">
                    API keys and settings for third-party services, such as an AI provider. Read in functions with
                    <code class="rounded border bg-muted px-1 font-mono text-[11px]">ctx.Env("NAME")</code>; values are
                    write-only.
                </p>
            </div>
        </div>

        <form novalidate class="flex flex-col gap-2" @submit.prevent="save">
            <div class="grid grid-cols-2 gap-2">
                <Field label="Name" for="env-name">
                    <Input
                        id="env-name"
                        v-model="name"
                        placeholder="OPENAI_API_KEY"
                        autocomplete="off"
                        spellcheck="false"
                        class="font-mono text-xs"
                        :aria-invalid="!!name && !nameValid"
                    />
                </Field>
                <Field label="Value" for="env-value">
                    <Input
                        id="env-value"
                        v-model="value"
                        type="password"
                        placeholder="sk-…"
                        autocomplete="new-password"
                        class="font-mono text-xs"
                    />
                </Field>
            </div>
            <p v-if="name && !nameValid" class="text-xs text-destructive">
                Use letters, digits and underscores, starting with a letter or underscore.
            </p>
            <Button type="submit" variant="outline" size="sm" class="self-end" :disabled="saving">
                <Loader2 v-if="saving" class="animate-spin" />
                {{ secrets.some((s) => s.name === name) ? 'Update variable' : 'Add variable' }}
            </Button>
        </form>

        <ul v-if="secrets.length" class="divide-y rounded-md border">
            <li v-for="s in secrets" :key="s.name" class="group flex items-center gap-2 px-3 py-2">
                <button
                    type="button"
                    class="min-w-0 flex-1 truncate text-left font-mono text-xs text-foreground hover:text-brand-text"
                    :title="`Replace the value of ${s.name}`"
                    @click="edit(s)"
                >
                    {{ s.name }}
                </button>
                <span class="shrink-0 text-[11px] text-muted-foreground">{{ timeAgo(s.created_at) }}</span>
                <Button
                    variant="ghost"
                    size="icon-xs"
                    :aria-label="`Delete ${s.name}`"
                    class="hover:text-destructive"
                    @click="remove(s)"
                >
                    <Trash2 />
                </Button>
            </li>
        </ul>
        <p v-else class="rounded-md border border-dashed px-3 py-4 text-center text-xs text-muted-foreground">
            No variables yet. Add API keys here instead of hard-coding them in functions.
        </p>
    </section>
</template>
