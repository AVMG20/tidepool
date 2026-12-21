<script setup lang="ts">
import { router, useForm } from '@inertiajs/vue3';
import { Loader2, LogIn, Pencil, Plus, Trash2 } from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import { toast } from 'vue-sonner';
import CopyField from '@/components/CopyField.vue';
import EmptyState from '@/components/EmptyState.vue';
import Field from '@/components/Field.vue';
import PageHeader from '@/components/PageHeader.vue';
import { Badge } from '@/components/ui/badge';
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
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { confirm } from '@/composables/useConfirm';
import AppLayout from '@/layouts/AppLayout.vue';
import type { OAuthConnection, OAuthProviderName } from '@/types';

const props = defineProps<{
    connections: OAuthConnection[];
    providers: { value: OAuthProviderName; label: string }[];
    callback_url: string;
}>();

const consoles: Record<string, { label: string; href: string }> = {
    github: {
        label: 'GitHub → Settings → Developer settings → OAuth Apps',
        href: 'https://github.com/settings/developers',
    },
    google: {
        label: 'Google Cloud → APIs & Services → Credentials',
        href: 'https://console.cloud.google.com/apis/credentials',
    },
    discord: {
        label: 'Discord Developer Portal → OAuth2',
        href: 'https://discord.com/developers/applications',
    },
};

const editing = ref<OAuthConnection | null>(null);
const open = ref(false);
const form = useForm({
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
const isCustom = computed(() => form.provider === 'custom');
const providerConsole = computed(() => consoles[form.provider]);

function openCreate() {
    editing.value = null;
    form.defaults({
        provider: 'github',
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
    form.reset();
    form.clearErrors();
    open.value = true;
}

function openEdit(c: OAuthConnection) {
    editing.value = c;
    form.defaults({
        provider: c.provider,
        slug: c.slug,
        name: c.name,
        client_id: c.client_id,
        client_secret: '',
        scopes: (c.scopes ?? []).join(' '),
        issuer: c.issuer ?? '',
        authorize_url: c.authorize_url ?? '',
        token_url: c.token_url ?? '',
        userinfo_url: c.userinfo_url ?? '',
        trust_email: c.trust_email,
    });
    form.reset();
    form.clearErrors();
    open.value = true;
}

// Built-in providers verify emails themselves; a custom provider is only as
// trustworthy as whoever runs it, so it starts off untrusted.
watch(
    () => form.provider,
    (provider) => {
        if (!editing.value) form.trust_email = provider !== 'custom';
    },
);

function submit() {
    const options = {
        preserveScroll: true,
        onSuccess: () => {
            open.value = false;
        },
    };
    form.transform((data) => ({
        ...data,
        scopes: data.scopes.split(/[\s,]+/).filter(Boolean),
    }));
    if (editing.value) form.put(`/account/oauth/${editing.value.id}`, options);
    else form.post('/account/oauth', options);
}

async function remove(c: OAuthConnection) {
    const used = c.projects?.length ?? 0;
    const ok = await confirm({
        title: `Delete “${c.name}”?`,
        description: used
            ? `${used} project${used === 1 ? '' : 's'} use this connection. Their users can no longer sign in with it. Existing sessions keep working.`
            : 'No project uses this connection.',
        confirmText: 'Delete connection',
        destructive: true,
    });
    if (!ok) return;
    router.delete(`/account/oauth/${c.id}`, {
        preserveScroll: true,
        onError: () => toast.error('Could not delete the connection'),
    });
}

function label(p: string) {
    return props.providers.find((x) => x.value === p)?.label ?? p;
}
</script>

<template>
    <AppLayout title="OAuth connections">
        <PageHeader
            title="OAuth connections"
            description="Register an OAuth app once, then let the end users of any of your projects sign in with it. Secrets are encrypted and never shown again."
        >
            <Button @click="openCreate"><Plus /> New connection</Button>
        </PageHeader>

        <div class="grid gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]">
            <section aria-labelledby="connections-heading" class="min-w-0">
                <h2 id="connections-heading" class="sr-only">Your connections</h2>
                <EmptyState
                    v-if="connections.length === 0"
                    :icon="LogIn"
                    title="No OAuth connections"
                    description="Add GitHub, Google, Discord or any OAuth 2.0 / OpenID Connect provider, then enable it on a project's Auth page."
                >
                    <Button variant="outline" @click="openCreate"><Plus /> Add a connection</Button>
                </EmptyState>
                <div v-else class="overflow-hidden rounded-lg border bg-card">
                    <Table>
                        <TableHeader>
                            <TableRow>
                                <TableHead>Name</TableHead>
                                <TableHead>Provider</TableHead>
                                <TableHead>Client ID</TableHead>
                                <TableHead>Enabled on</TableHead>
                                <TableHead class="w-20"><span class="sr-only">Actions</span></TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            <TableRow v-for="c in connections" :key="c.id">
                                <TableCell>
                                    <div class="flex flex-col">
                                        <span class="font-medium text-foreground">{{ c.name }}</span>
                                        <span class="font-mono text-[11px] text-muted-foreground"
                                            >provider={{ c.slug }}</span
                                        >
                                    </div>
                                </TableCell>
                                <TableCell><Badge variant="secondary">{{ label(c.provider) }}</Badge></TableCell>
                                <TableCell class="max-w-48 truncate font-mono text-xs text-muted-foreground">{{
                                    c.client_id
                                }}</TableCell>
                                <TableCell>
                                    <div v-if="c.projects?.length" class="flex flex-wrap gap-1">
                                        <Badge v-for="r in c.projects" :key="r" variant="outline" class="font-mono">{{
                                            r
                                        }}</Badge>
                                    </div>
                                    <span v-else class="text-muted-foreground">No projects</span>
                                </TableCell>
                                <TableCell>
                                    <div class="flex items-center justify-end gap-1">
                                        <Button
                                            variant="ghost"
                                            size="icon-sm"
                                            :aria-label="`Edit ${c.name}`"
                                            @click="openEdit(c)"
                                            ><Pencil
                                        /></Button>
                                        <Button
                                            variant="ghost"
                                            size="icon-sm"
                                            :aria-label="`Delete ${c.name}`"
                                            @click="remove(c)"
                                            ><Trash2
                                        /></Button>
                                    </div>
                                </TableCell>
                            </TableRow>
                        </TableBody>
                    </Table>
                </div>
            </section>

            <aside class="flex min-w-0 flex-col gap-4 rounded-lg border bg-card p-4">
                <h2 class="text-sm font-medium">Callback URL</h2>
                <p class="text-xs leading-5 text-muted-foreground">
                    Register this as the redirect (callback) URL of every OAuth app. All projects share it.
                </p>
                <CopyField :value="callback_url" label="Callback URL" wrap />
                <p class="text-xs leading-5 text-muted-foreground">
                    Then open a project's
                    <strong class="text-foreground">Auth</strong> page to enable the connection and list the URLs your
                    app may be sent back to.
                </p>
                <Link href="/docs/oauth" class="text-xs text-brand-text hover:underline">OAuth sign-in guide →</Link>
            </aside>
        </div>

        <Dialog v-model:open="open">
            <DialogContent class="sm:max-w-lg">
                <form novalidate class="flex flex-col gap-5" @submit.prevent="submit">
                    <DialogHeader>
                        <DialogTitle>{{ editing ? `Edit ${editing.name}` : 'New OAuth connection' }}</DialogTitle>
                        <DialogDescription>
                            <template v-if="providerConsole">
                                Create the app in
                                <a
                                    :href="providerConsole.href"
                                    target="_blank"
                                    rel="noreferrer"
                                    class="text-brand-text hover:underline"
                                    >{{ providerConsole.label }}</a
                                >
                                with the callback URL below.
                            </template>
                            <template v-else
                                >Any OAuth 2.0 provider, or an OpenID Connect issuer such as Keycloak, Auth0, Okta or
                                GitLab.</template
                            >
                        </DialogDescription>
                    </DialogHeader>
                    <CopyField :value="callback_url" label="Callback URL" />
                    <div class="grid gap-4 sm:grid-cols-2">
                        <Field label="Provider" for="oauth-provider" :error="form.errors.provider">
                            <Select v-model="form.provider" :disabled="!!editing">
                                <SelectTrigger id="oauth-provider" class="w-full"><SelectValue /></SelectTrigger>
                                <SelectContent>
                                    <SelectItem v-for="p in providers" :key="p.value" :value="p.value">{{
                                        p.label
                                    }}</SelectItem>
                                </SelectContent>
                            </Select>
                        </Field>
                        <Field
                            label="Slug"
                            for="oauth-slug"
                            :optional="!isCustom"
                            hint="The provider name apps pass to sign-in."
                            :error="form.errors.slug"
                        >
                            <Input
                                id="oauth-slug"
                                v-model="form.slug"
                                maxlength="40"
                                :placeholder="isCustom ? 'company-sso' : form.provider"
                                class="font-mono"
                            />
                        </Field>
                    </div>
                    <Field label="Display name" for="oauth-name" optional :error="form.errors.name">
                        <Input
                            id="oauth-name"
                            v-model="form.name"
                            maxlength="100"
                            :placeholder="label(form.provider)"
                        />
                    </Field>
                    <Field label="Client ID" for="oauth-client-id" :error="form.errors.client_id">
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
                        :optional="!!editing"
                        :hint="
                            editing
                                ? 'Leave empty to keep the current secret.'
                                : 'Encrypted at rest and never shown again.'
                        "
                        :error="form.errors.client_secret"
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
                            :error="form.errors.issuer"
                        >
                            <Input id="oauth-issuer" v-model="form.issuer" type="url" />
                        </Field>
                        <Field label="Authorize URL" for="oauth-authorize" optional :error="form.errors.authorize_url">
                            <Input id="oauth-authorize" v-model="form.authorize_url" type="url" />
                        </Field>
                        <Field label="Token URL" for="oauth-token" optional :error="form.errors.token_url">
                            <Input id="oauth-token" v-model="form.token_url" type="url" />
                        </Field>
                        <Field label="Userinfo URL" for="oauth-userinfo" optional :error="form.errors.userinfo_url">
                            <Input id="oauth-userinfo" v-model="form.userinfo_url" type="url" />
                        </Field>
                    </template>
                    <Field
                        label="Scopes"
                        for="oauth-scopes"
                        optional
                        hint="Space separated. Leave empty to use the provider defaults (email and profile)."
                        :error="form.errors.scopes"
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
                                A user who signed up with another provider can sign in with this one when the verified
                                email matches. Accounts with a password are never joined this way: those users connect
                                the provider from their account.
                            </span>
                        </span>
                    </label>
                    <DialogFooter>
                        <Button type="button" variant="outline" @click="open = false">Cancel</Button>
                        <Button type="submit" :disabled="form.processing">
                            <Loader2 v-if="form.processing" class="animate-spin" />
                            {{ editing ? 'Save changes' : 'Create connection' }}
                        </Button>
                    </DialogFooter>
                </form>
            </DialogContent>
        </Dialog>
    </AppLayout>
</template>
