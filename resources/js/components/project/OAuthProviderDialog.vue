<script setup lang="ts">
import { Loader2 } from '@lucide/vue';
import { computed, reactive, ref, watch } from 'vue';
import { toast } from 'vue-sonner';
import CopyField from '@/components/CopyField.vue';
import Field from '@/components/Field.vue';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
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
import type { OAuthProvider, OAuthProviderName } from '@/types';

/** Adds an OAuth provider to the project, or edits `provider`. */
const props = defineProps<{ provider: OAuthProvider | null; callbackUrl: string }>();
const open = defineModel<boolean>('open', { required: true });
const emit = defineEmits<{ saved: [] }>();

const kinds: Record<OAuthProviderName, { label: string; console?: string; href?: string }> = {
    github: {
        label: 'GitHub',
        console: 'GitHub → Settings → Developer settings → OAuth Apps',
        href: 'https://github.com/settings/developers',
    },
    google: {
        label: 'Google',
        console: 'Google Cloud → APIs & Services → Credentials',
        href: 'https://console.cloud.google.com/apis/credentials',
    },
    discord: {
        label: 'Discord',
        console: 'Discord Developer Portal → OAuth2',
        href: 'https://discord.com/developers/applications',
    },
    custom: { label: 'Custom (OAuth 2.0 / OIDC)' },
};

const api = useApi();
const form = reactive({
    provider: 'github' as OAuthProviderName,
    slug: '',
    name: '',
    client_id: '',
    client_secret: '',
    scopes: '',
    issuer: '',
    authorize_url: '',
    token_url: '',
    userinfo_url: '',
    trust_email: true,
});
const saving = ref(false);
const error = ref<string | null>(null);
const kind = computed(() => kinds[form.provider]);
const isCustom = computed(() => form.provider === 'custom');
const complete = computed(
    () => form.client_id && (props.provider || form.client_secret) && (!isCustom.value || form.slug),
);

watch(open, (isOpen) => {
    if (!isOpen) return;
    const p = props.provider;
    error.value = null;
    Object.assign(form, {
        provider: p?.provider ?? 'github',
        slug: p?.slug ?? '',
        name: p?.name ?? '',
        client_id: p?.client_id ?? '',
        client_secret: '',
        scopes: (p?.scopes ?? []).join(' '),
        issuer: p?.issuer ?? '',
        authorize_url: p?.authorize_url ?? '',
        token_url: p?.token_url ?? '',
        userinfo_url: p?.userinfo_url ?? '',
        trust_email: p?.trust_email ?? true,
    });
});

// Built-in providers verify emails themselves; a custom provider is only as
// trustworthy as whoever runs it, so it starts off untrusted.
watch(
    () => form.provider,
    (provider) => {
        if (!props.provider) form.trust_email = provider !== 'custom';
    },
);

async function submit() {
    error.value = null;
    saving.value = true;
    const body = { ...form, scopes: form.scopes.split(/[\s,]+/).filter(Boolean) };
    const res = props.provider
        ? await api.patch<OAuthProvider>(`/auth/providers/${encodeURIComponent(props.provider.slug)}`, body)
        : await api.post<OAuthProvider>('/auth/providers', body);
    saving.value = false;
    if (res.error) {
        error.value = res.error.message;
        return;
    }
    open.value = false;
    toast.success(props.provider ? `Saved ${res.data.name}` : `Users can now sign in with ${res.data.name}`);
    emit('saved');
}
</script>

<template>
    <Dialog v-model:open="open">
        <DialogContent class="sm:max-w-lg">
            <form novalidate class="flex flex-col gap-5" @submit.prevent="submit">
                <DialogHeader>
                    <DialogTitle>{{ provider ? `Edit ${provider.name}` : 'Add a sign-in provider' }}</DialogTitle>
                    <DialogDescription>
                        <template v-if="kind.href">
                            Create the app in
                            <a :href="kind.href" target="_blank" rel="noreferrer" class="text-brand-text hover:underline">{{
                                kind.console
                            }}</a>
                            with the callback URL below.
                        </template>
                        <template v-else
                            >Any OAuth 2.0 provider, or an OpenID Connect issuer such as Keycloak, Auth0, Okta or
                            GitLab.</template
                        >
                    </DialogDescription>
                </DialogHeader>
                <CopyField :value="callbackUrl" label="Callback URL" />
                <div class="grid gap-4 sm:grid-cols-2">
                    <Field label="Provider" for="oauth-provider">
                        <Select v-model="form.provider" :disabled="!!provider">
                            <SelectTrigger id="oauth-provider" class="w-full"><SelectValue /></SelectTrigger>
                            <SelectContent>
                                <SelectItem v-for="(k, value) in kinds" :key="value" :value="value">{{
                                    k.label
                                }}</SelectItem>
                            </SelectContent>
                        </Select>
                    </Field>
                    <Field label="Slug" for="oauth-slug" :optional="!isCustom" hint="The provider name apps pass to sign-in.">
                        <Input
                            id="oauth-slug"
                            v-model="form.slug"
                            maxlength="40"
                            :disabled="isCustom && !!provider"
                            :placeholder="isCustom ? 'company-sso' : form.provider"
                            class="font-mono"
                        />
                    </Field>
                </div>
                <Field label="Display name" for="oauth-name" optional>
                    <Input id="oauth-name" v-model="form.name" maxlength="100" :placeholder="isCustom ? 'Company SSO' : kind.label" />
                </Field>
                <Field label="Client ID" for="oauth-client-id">
                    <Input
                        id="oauth-client-id"
                        v-model="form.client_id"
                        maxlength="255"
                        autocomplete="off"
                        class="font-mono"
                    />
                </Field>
                <Field
                    label="Client secret"
                    for="oauth-client-secret"
                    :optional="!!provider"
                    :hint="provider ? 'Leave empty to keep the current secret.' : 'Encrypted at rest and never shown again.'"
                >
                    <Input
                        id="oauth-client-secret"
                        v-model="form.client_secret"
                        type="password"
                        maxlength="2048"
                        autocomplete="new-password"
                        class="font-mono"
                    />
                </Field>
                <template v-if="isCustom">
                    <Field
                        label="Issuer"
                        for="oauth-issuer"
                        optional
                        hint="OpenID Connect issuer, such as auth.example.com/realms/main. Its discovery document fills in the URLs below."
                    >
                        <Input id="oauth-issuer" v-model="form.issuer" type="url" />
                    </Field>
                    <Field label="Authorize URL" for="oauth-authorize" optional>
                        <Input id="oauth-authorize" v-model="form.authorize_url" type="url" />
                    </Field>
                    <Field label="Token URL" for="oauth-token" optional>
                        <Input id="oauth-token" v-model="form.token_url" type="url" />
                    </Field>
                    <Field label="Userinfo URL" for="oauth-userinfo" optional>
                        <Input id="oauth-userinfo" v-model="form.userinfo_url" type="url" />
                    </Field>
                </template>
                <Field
                    label="Scopes"
                    for="oauth-scopes"
                    optional
                    hint="Space separated. Leave empty to use the provider defaults (email and profile)."
                >
                    <Input
                        id="oauth-scopes"
                        v-model="form.scopes"
                        class="font-mono"
                        :placeholder="isCustom ? 'openid email profile' : ''"
                    />
                </Field>
                <label class="flex items-start gap-2.5 text-sm">
                    <Checkbox v-model="form.trust_email" class="mt-0.5" />
                    <span class="flex flex-col gap-0.5">
                        <span>Trust verified emails</span>
                        <span class="text-xs text-muted-foreground">
                            A user who signed up with another provider can sign in with this one when the verified email
                            matches. Accounts with a password are never joined this way: those users connect the
                            provider from their account.
                        </span>
                    </span>
                </label>
                <p v-if="error" role="alert" class="text-xs text-destructive">{{ error }}</p>
                <DialogFooter>
                    <Button type="button" variant="outline" @click="open = false">Cancel</Button>
                    <Button type="submit" :disabled="saving || !complete">
                        <Loader2 v-if="saving" class="animate-spin" />
                        {{ provider ? 'Save changes' : 'Add provider' }}
                    </Button>
                </DialogFooter>
            </form>
        </DialogContent>
    </Dialog>
</template>
