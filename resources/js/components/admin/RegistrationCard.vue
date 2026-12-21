<script setup lang="ts">
import { DoorClosed, DoorOpen, Loader2, Ticket } from '@lucide/vue';
import { ref } from 'vue';
import { toast } from 'vue-sonner';
import { webJson } from '@/composables/useWebJson';
import { cn } from '@/lib/utils';
import type { RegistrationMode } from '@/types';

const mode = defineModel<RegistrationMode>({ required: true });
const saving = ref<RegistrationMode | null>(null);

const options: { value: RegistrationMode; label: string; description: string; icon: typeof DoorOpen }[] = [
    { value: 'open', label: 'Open', description: 'Anyone who can reach this install can sign up.', icon: DoorOpen },
    { value: 'invite', label: 'Invite only', description: 'People sign up with an invite link you create below.', icon: Ticket },
    { value: 'closed', label: 'Closed', description: 'Nobody can sign up. Admins listed in TIDEPOOL_ADMIN_EMAILS still can.', icon: DoorClosed },
];

async function choose(value: RegistrationMode) {
    if (value === mode.value || saving.value) return;
    saving.value = value;
    const res = await webJson<{ registration: RegistrationMode }>('PUT', '/admin/settings', { registration: value });
    saving.value = null;
    if (res.error) {
        toast.error(res.error.errors.registration ?? res.error.message);
        return;
    }
    mode.value = res.data.registration;
    toast.success(`Registration is now ${options.find((o) => o.value === res.data.registration)?.label.toLowerCase()}`);
}
</script>

<template>
    <section class="flex flex-col gap-3 rounded-xl border bg-card p-5" aria-labelledby="registration-heading">
        <div>
            <h2 id="registration-heading" class="text-sm font-semibold">Registration</h2>
            <p class="text-sm text-muted-foreground">Who can create an account on this install.</p>
        </div>
        <div role="radiogroup" aria-labelledby="registration-heading" class="grid gap-2 sm:grid-cols-3">
            <button
                v-for="o in options"
                :key="o.value"
                type="button"
                role="radio"
                :aria-checked="mode === o.value"
                :class="
                    cn(
                        'flex flex-col items-start gap-1.5 rounded-lg border bg-surface-2 p-3 text-left transition-colors hover:border-border-strong focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:outline-none',
                        mode === o.value && 'border-brand/60 bg-brand/8 ring-1 ring-brand/30',
                    )
                "
                @click="choose(o.value)"
            >
                <span class="flex items-center gap-2 text-sm font-medium">
                    <Loader2 v-if="saving === o.value" class="size-4 animate-spin" />
                    <component :is="o.icon" v-else :class="cn('size-4', mode === o.value ? 'text-brand-text' : 'text-muted-foreground')" />
                    {{ o.label }}
                </span>
                <span class="text-xs text-muted-foreground">{{ o.description }}</span>
            </button>
        </div>
    </section>
</template>
