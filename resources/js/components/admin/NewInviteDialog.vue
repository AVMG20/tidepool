<script setup lang="ts">
import { Loader2 } from '@lucide/vue';
import { reactive, ref, watch } from 'vue';
import { toast } from 'vue-sonner';
import CopyField from '@/components/CopyField.vue';
import Field from '@/components/Field.vue';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { webJson } from '@/composables/useWebJson';
import type { Invite } from '@/types';

const open = defineModel<boolean>('open', { required: true });
const emit = defineEmits<{ created: [invite: Invite] }>();

const form = reactive({ email: '', max_uses: '1', expires_in_days: '14' });
const errors = ref<Record<string, string>>({});
const saving = ref(false);
const created = ref<Invite | null>(null);

watch(open, (o) => {
    if (o) {
        form.email = '';
        form.max_uses = '1';
        form.expires_in_days = '14';
        errors.value = {};
        created.value = null;
    }
});

function num(v: string): number | null {
    const n = Number.parseInt(v, 10);
    return Number.isFinite(n) && n > 0 ? n : null;
}

async function submit() {
    saving.value = true;
    const res = await webJson<Invite>('POST', '/admin/invites', {
        email: form.email.trim() || null,
        max_uses: num(form.max_uses),
        expires_in_days: num(form.expires_in_days),
    });
    saving.value = false;
    if (res.error) {
        errors.value = res.error.errors;
        if (!Object.keys(res.error.errors).length) toast.error(res.error.message);
        return;
    }
    created.value = res.data;
    emit('created', res.data);
}
</script>

<template>
    <Dialog v-model:open="open">
        <DialogContent class="sm:max-w-md">
            <DialogHeader>
                <DialogTitle>{{ created ? 'Invite link ready' : 'New invite' }}</DialogTitle>
                <DialogDescription>
                    {{
                        created
                            ? 'Send this link to the person you are inviting. It works while registration is invite only or open.'
                            : 'An invite link lets someone register while registration is invite only.'
                    }}
                </DialogDescription>
            </DialogHeader>

            <div v-if="created" class="flex flex-col gap-3">
                <CopyField label="Invite link" :value="created.url" />
                <p class="text-xs text-muted-foreground">
                    {{ created.email ? `Only ${created.email} can use it.` : 'Anyone with the link can use it.' }}
                    {{ created.max_uses ? `Valid for ${created.max_uses} sign-up${created.max_uses === 1 ? '' : 's'}.` : 'No use limit.' }}
                </p>
                <DialogFooter>
                    <Button @click="open = false">Done</Button>
                </DialogFooter>
            </div>

            <form novalidate v-else class="flex flex-col gap-4" @submit.prevent="submit">
                <Field label="Email" for="invite-email" optional hint="Lock the invite to one address." :error="errors.email">
                    <Input id="invite-email" v-model="form.email" type="email" placeholder="ada@example.com" autocomplete="off" />
                </Field>
                <div class="grid grid-cols-2 gap-3">
                    <Field label="Max uses" for="invite-uses" hint="Empty for unlimited." :error="errors.max_uses">
                        <Input id="invite-uses" v-model="form.max_uses" type="number" min="1" inputmode="numeric" />
                    </Field>
                    <Field label="Expires in (days)" for="invite-days" hint="Empty for never." :error="errors.expires_in_days">
                        <Input id="invite-days" v-model="form.expires_in_days" type="number" min="1" max="3650" inputmode="numeric" />
                    </Field>
                </div>
                <DialogFooter>
                    <Button type="button" variant="outline" @click="open = false">Cancel</Button>
                    <Button type="submit" :disabled="saving">
                        <Loader2 v-if="saving" class="animate-spin" />
                        Create invite
                    </Button>
                </DialogFooter>
            </form>
        </DialogContent>
    </Dialog>
</template>
