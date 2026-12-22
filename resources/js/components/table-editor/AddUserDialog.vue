<script setup lang="ts">
import { Loader2 } from '@lucide/vue';
import { reactive, ref, watch } from 'vue';
import { toast } from 'vue-sonner';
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
import { Textarea } from '@/components/ui/textarea';
import { useApi } from '@/composables/useApi';
import type { EndUser } from '@/types';

const open = defineModel<boolean>('open', { required: true });
const emit = defineEmits<{ added: [] }>();

const api = useApi();
const saving = ref(false);
const form = reactive({ email: '', password: '', data: '' });
const errors = reactive<{ data?: string; form?: string }>({});

watch(open, (o) => {
    if (!o) return;
    Object.assign(form, { email: '', password: '', data: '' });
    errors.data = errors.form = undefined;
});

async function submit() {
    errors.data = errors.form = undefined;
    if (!/^\S+@\S+\.\S+$/.test(form.email.trim())) {
        errors.form = 'Enter a valid email address.';
        return;
    }
    if (form.password.length < 6 || form.password.length > 72) {
        errors.form = 'The password needs 6 to 72 characters.';
        return;
    }
    let data: Record<string, unknown> | undefined;
    if (form.data.trim()) {
        try {
            const parsed = JSON.parse(form.data);
            if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) throw new Error();
            data = parsed;
        } catch {
            errors.data = 'Profile must be a JSON object, like {"name": "Ada"}.';
            return;
        }
    }
    saving.value = true;
    const res = await api.post<EndUser>('/users', { email: form.email.trim(), password: form.password, data });
    saving.value = false;
    if (res.error) {
        errors.form = res.error.message;
        return;
    }
    open.value = false;
    toast.success(`Created ${res.data.email}`);
    emit('added');
}
</script>

<template>
    <Dialog v-model:open="open">
        <DialogContent class="sm:max-w-md">
            <form novalidate class="flex flex-col gap-4" @submit.prevent="submit">
                <DialogHeader>
                    <DialogTitle>Add a user</DialogTitle>
                    <DialogDescription>The user can sign in right away with this email and password.</DialogDescription>
                </DialogHeader>
                <Field label="Email" for="user-email">
                    <Input id="user-email" v-model="form.email" type="email" autocomplete="off" placeholder="ada@example.com" required autofocus />
                </Field>
                <Field label="Password" for="user-password" hint="6 to 72 characters.">
                    <Input id="user-password" v-model="form.password" type="password" autocomplete="new-password" minlength="6" maxlength="72" required />
                </Field>
                <Field
                    label="Profile"
                    for="user-data"
                    optional
                    :error="errors.data"
                    hint="Values for the columns of your users table, as a JSON object."
                >
                    <Textarea id="user-data" v-model="form.data" rows="3" class="font-mono text-xs" placeholder='{"name": "Ada"}' />
                </Field>
                <p v-if="errors.form" class="text-sm text-destructive" role="alert">{{ errors.form }}</p>
                <DialogFooter>
                    <Button type="button" variant="outline" @click="open = false">Cancel</Button>
                    <Button type="submit" :disabled="saving">
                        <Loader2 v-if="saving" class="animate-spin" />
                        Add user
                    </Button>
                </DialogFooter>
            </form>
        </DialogContent>
    </Dialog>
</template>
