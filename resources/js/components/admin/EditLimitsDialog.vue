<script setup lang="ts">
import { Loader2 } from '@lucide/vue';
import { reactive, ref, watch } from 'vue';
import { toast } from 'vue-sonner';
import Field from '@/components/Field.vue';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { webJson } from '@/composables/useWebJson';
import { formatBytes } from '@/lib/format';
import type { AdminUser } from '@/types';

const GB = 1024 ** 3;

const props = defineProps<{ user: AdminUser | null }>();
const open = defineModel<boolean>('open', { required: true });
const emit = defineEmits<{ saved: [user: AdminUser] }>();

const form = reactive({ quotaGB: '', quotaDefault: false, maxProjects: '', projectsDefault: false });
const errors = ref<Record<string, string>>({});
const saving = ref(false);

watch(open, (o) => {
    if (!o || !props.user) return;
    form.quotaGB = String(+(props.user.quota_bytes / GB).toFixed(2));
    form.maxProjects = String(props.user.max_projects);
    form.quotaDefault = false;
    form.projectsDefault = false;
    errors.value = {};
});

async function submit() {
    if (!props.user) return;
    const quota = Number.parseFloat(form.quotaGB);
    const max = Number.parseInt(form.maxProjects, 10);
    if (!form.quotaDefault && !(quota >= 0)) {
        errors.value = { quota_bytes: 'Enter a size in GB (0 or more).' };
        return;
    }
    if (!form.projectsDefault && !(max >= 0)) {
        errors.value = { max_projects: 'Enter a whole number (0 or more).' };
        return;
    }
    saving.value = true;
    const res = await webJson<AdminUser>('PATCH', `/admin/users/${props.user.id}`, {
        quota_bytes: form.quotaDefault ? null : Math.round(quota * GB),
        max_projects: form.projectsDefault ? null : max,
    });
    saving.value = false;
    if (res.error) {
        errors.value = res.error.errors;
        if (!Object.keys(res.error.errors).length) toast.error(res.error.message);
        return;
    }
    emit('saved', res.data);
    toast.success(`Limits updated for ${res.data.email}`);
    open.value = false;
}
</script>

<template>
    <Dialog v-model:open="open">
        <DialogContent class="sm:max-w-md">
            <DialogHeader>
                <DialogTitle>Edit limits</DialogTitle>
                <DialogDescription v-if="user">
                    {{ user.email }} uses {{ formatBytes(user.usage_bytes) }} across {{ user.projects }}
                    project{{ user.projects === 1 ? '' : 's' }}.
                </DialogDescription>
            </DialogHeader>
            <form novalidate class="flex flex-col gap-4" @submit.prevent="submit">
                <Field label="Storage quota (GB)" for="limit-quota" hint="Database files plus stored objects." :error="errors.quota_bytes">
                    <Input id="limit-quota" v-model="form.quotaGB" type="number" min="0" step="0.5" :disabled="form.quotaDefault" />
                    <label class="flex items-center gap-2 text-xs text-muted-foreground">
                        <Checkbox v-model="form.quotaDefault" /> Use the install default
                    </label>
                </Field>
                <Field label="Max projects" for="limit-projects" :error="errors.max_projects">
                    <Input id="limit-projects" v-model="form.maxProjects" type="number" min="0" step="1" :disabled="form.projectsDefault" />
                    <label class="flex items-center gap-2 text-xs text-muted-foreground">
                        <Checkbox v-model="form.projectsDefault" /> Use the install default
                    </label>
                </Field>
                <DialogFooter>
                    <Button type="button" variant="outline" @click="open = false">Cancel</Button>
                    <Button type="submit" :disabled="saving">
                        <Loader2 v-if="saving" class="animate-spin" />
                        Save limits
                    </Button>
                </DialogFooter>
            </form>
        </DialogContent>
    </Dialog>
</template>
