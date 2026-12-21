<script setup lang="ts">
import { Form, usePage } from '@inertiajs/vue3';
import { DoorClosed, Loader2, Ticket } from '@lucide/vue';
import { computed } from 'vue';
import Field from '@/components/Field.vue';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import AuthLayout from '@/layouts/AuthLayout.vue';
import type { RegistrationMode } from '@/types';

const props = withDefaults(
    defineProps<{
        registration?: RegistrationMode;
        invite?: { token: string; email: string | null } | null;
    }>(),
    { registration: 'open', invite: null },
);

const page = usePage();
const urlInvite = computed(() => new URLSearchParams(page.url.split('?')[1] ?? '').get('invite') ?? '');
const inviteToken = computed(() => props.invite?.token ?? urlInvite.value);
const lockedEmail = computed(() => props.invite?.email ?? null);

/** The server only validates an invite it knows; a token it rejected comes back as invite: null. */
const invalidInvite = computed(() => !!urlInvite.value && !props.invite);
const canRegister = computed(() => props.registration === 'open' || !!props.invite);

const title = computed(() => {
    if (props.invite) return "You're invited";
    if (props.registration === 'closed') return 'Registration is closed';
    if (props.registration === 'invite') return 'Invite only';
    return 'Create your account';
});

const description = computed(() => {
    if (props.invite) return 'Create your account to start building on Tidepool.';
    if (props.registration === 'open') return 'Start a project in seconds. Your first database is one click away.';
    return undefined;
});
</script>

<template>
    <AuthLayout :title="title" :description="description">
        <div
            v-if="!canRegister"
            role="status"
            class="flex flex-col gap-3 rounded-xl border bg-card p-4 text-sm"
        >
            <div class="flex items-start gap-3">
                <div class="flex size-8 shrink-0 items-center justify-center rounded-lg border bg-surface-2 text-muted-foreground">
                    <component :is="registration === 'closed' ? DoorClosed : Ticket" class="size-4" />
                </div>
                <div class="flex flex-col gap-1">
                    <p v-if="invalidInvite" class="font-medium text-foreground">This invite link is no longer valid.</p>
                    <p v-else class="font-medium text-foreground">
                        {{ registration === 'closed' ? 'New accounts are turned off.' : 'You need an invite to sign up.' }}
                    </p>
                    <p class="text-muted-foreground">
                        <template v-if="invalidInvite">
                            It may have expired or already been used. Ask the person who sent it for a new one.
                        </template>
                        <template v-else-if="registration === 'closed'">
                            The admin of this Tidepool install has closed registration. If you need an account, contact
                            them directly.
                        </template>
                        <template v-else>
                            Ask an admin of this install for an invite link, then open it to create your account.
                        </template>
                    </p>
                </div>
            </div>
            <p class="text-xs text-subtle-foreground">
                Admins listed in the install's configuration can still register below.
            </p>
        </div>

        <Form
            action="/register"
            method="post"
            :reset-on-error="['password', 'password_confirmation']"
            class="flex flex-col gap-4"
            #default="{ errors, processing }"
        >
            <input v-if="inviteToken" type="hidden" name="invite" :value="inviteToken" />
            <Field label="Name" for="name" :error="errors.name">
                <Input id="name" name="name" autocomplete="name" placeholder="Ada Lovelace" required autofocus :aria-invalid="!!errors.name" />
            </Field>
            <Field
                label="Email"
                for="email"
                :error="errors.email ?? errors.invite"
                :hint="lockedEmail ? 'This invite is for this address.' : undefined"
            >
                <Input
                    id="email"
                    name="email"
                    type="email"
                    autocomplete="email"
                    placeholder="you@example.com"
                    required
                    :default-value="lockedEmail ?? undefined"
                    :readonly="!!lockedEmail"
                    :aria-invalid="!!(errors.email ?? errors.invite)"
                />
            </Field>
            <Field label="Password" for="password" :error="errors.password" hint="At least 8 characters.">
                <Input
                    id="password"
                    name="password"
                    type="password"
                    autocomplete="new-password"
                    minlength="8"
                    required
                    :aria-invalid="!!errors.password"
                />
            </Field>
            <Field label="Confirm password" for="password_confirmation" :error="errors.password_confirmation">
                <Input
                    id="password_confirmation"
                    name="password_confirmation"
                    type="password"
                    autocomplete="new-password"
                    required
                    :aria-invalid="!!errors.password_confirmation"
                />
            </Field>
            <Button type="submit" size="lg" class="mt-2 w-full" :variant="canRegister ? 'default' : 'outline'" :disabled="processing">
                <Loader2 v-if="processing" class="animate-spin" />
                {{ canRegister ? 'Create account' : 'Register as admin' }}
            </Button>
        </Form>
        <p class="text-center text-sm text-muted-foreground">
            Already have an account?
            <Link href="/login" class="text-foreground underline underline-offset-4 hover:text-brand-text">Sign in</Link>
        </p>
    </AuthLayout>
</template>
