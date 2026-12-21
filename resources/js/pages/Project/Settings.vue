<script setup lang="ts">
import { router } from '@inertiajs/vue3';
import { Loader2, Trash2 } from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import { toast } from 'vue-sonner';
import Field from '@/components/Field.vue';
import KeyValue from '@/components/KeyValue.vue';
import PageHeader from '@/components/PageHeader.vue';
import BackupsSection from '@/components/project/BackupsSection.vue';
import EnvVarsCard from '@/components/project/EnvVarsCard.vue';
import FeatureList from '@/components/project/FeatureList.vue';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { apiRequest } from '@/composables/useApi';
import { confirm } from '@/composables/useConfirm';
import ProjectLayout from '@/layouts/ProjectLayout.vue';
import { formatDate } from '@/lib/format';
import type { Backup, BackupSettings, Project, Secret } from '@/types';

const props = defineProps<{
    project: Project;
    token: string;
    secrets: Secret[];
    backups: Backup[];
    auto_backups: BackupSettings;
    max_manual: number;
}>();

const url = computed(() => `/api/v1/projects/${encodeURIComponent(props.project.ref)}`);
const name = ref(props.project.name);
watch(
    () => props.project.name,
    (n) => (name.value = n),
);
const saving = ref(false);
const deleting = ref(false);
const nameError = ref<string | null>(null);
const dirty = computed(() => name.value.trim() !== props.project.name && name.value.trim() !== '');

async function rename() {
    if (!dirty.value) {
        nameError.value = name.value.trim() ? 'That is already the name.' : 'Enter a name.';
        return;
    }
    saving.value = true;
    nameError.value = null;
    const res = await apiRequest('PATCH', url.value, props.token, { name: name.value.trim() });
    saving.value = false;
    if (res.error) {
        nameError.value = res.error.message;
        toast.error('Could not rename the project', { description: res.error.message });
        return;
    }
    toast.success('Project renamed');
    router.reload();
}

async function destroy() {
    const ok = await confirm({
        title: `Delete ${props.project.name}?`,
        description:
            'This permanently deletes the database, every row, stored file, function, webhook, end user and API key of this project. Agents using its keys stop working immediately.',
        confirmText: 'Delete project',
        destructive: true,
        typeToConfirm: props.project.name,
    });
    if (!ok) return;
    deleting.value = true;
    const res = await apiRequest('DELETE', url.value, props.token);
    deleting.value = false;
    if (res.error) {
        toast.error('Could not delete the project', { description: res.error.message });
        return;
    }
    toast.success(`${props.project.name} was deleted`);
    router.visit('/projects');
}
</script>

<template>
    <ProjectLayout title="Settings">
        <PageHeader title="Project settings" description="General information, environment variables, backups and irreversible actions." />

        <section aria-labelledby="general-heading" class="flex flex-col gap-3">
            <h2 id="general-heading" class="text-sm font-medium">General</h2>
            <form novalidate class="flex flex-col gap-4 rounded-lg border bg-card p-4" @submit.prevent="rename">
                <Field label="Project name" for="project-name" :error="nameError">
                    <div class="flex max-w-md gap-2">
                        <Input id="project-name" v-model="name" maxlength="64" required />
                        <Button type="submit" :disabled="!dirty || saving">
                            <Loader2 v-if="saving" class="animate-spin" />
                            Save
                        </Button>
                    </div>
                </Field>
            </form>
            <KeyValue
                :items="[
                    { label: 'Project ref', value: project.ref, mono: true },
                    { label: 'Created', value: formatDate(project.created_at) },
                    { label: 'API URL', value: project.api_url, mono: true },
                    { label: 'REST endpoint', value: `${project.api_url}/rest/v1/${project.ref}`, mono: true },
                    { label: 'MCP endpoint', value: `${project.api_url}/mcp/${project.ref}`, mono: true },
                ]"
            />
        </section>

        <section id="features" aria-labelledby="features-heading" class="flex scroll-mt-6 flex-col gap-3">
            <div>
                <h2 id="features-heading" class="text-sm font-medium">Features</h2>
                <p class="text-xs text-muted-foreground">
                    Choose which sections appear in the sidebar. Hidden features keep working through the API and MCP.
                </p>
            </div>
            <div class="rounded-lg border bg-card px-4 py-1.5">
                <FeatureList :features="project.features ?? []" />
            </div>
        </section>

        <EnvVarsCard :initial="secrets ?? []" />

        <BackupsSection :project="project" :backups="backups" :auto="auto_backups" :max-manual="max_manual" />

        <section aria-labelledby="danger-heading" class="flex flex-col gap-3">
            <h2 id="danger-heading" class="text-sm font-medium text-destructive">Danger zone</h2>
            <div class="flex flex-col gap-4 rounded-lg border border-destructive/40 bg-destructive/5 p-4 sm:flex-row sm:items-center">
                <div class="flex-1">
                    <p class="text-sm font-medium">Delete this project</p>
                    <p class="text-xs text-muted-foreground">
                        Removes the Turso database file, its backups, storage objects and all keys. There is no undo.
                    </p>
                </div>
                <Button variant="destructive" :disabled="deleting" @click="destroy">
                    <Loader2 v-if="deleting" class="animate-spin" />
                    <Trash2 v-else />
                    Delete project
                </Button>
            </div>
        </section>
    </ProjectLayout>
</template>
