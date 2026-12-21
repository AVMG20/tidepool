<script setup lang="ts">
import { router } from '@inertiajs/vue3';
import { BadgeCheck, Loader2, LogOut, Plus, Search, Table2, Trash2, UserRound, Users } from '@lucide/vue';
import { computed, reactive, ref } from 'vue';
import { toast } from 'vue-sonner';
import CodeBlock from '@/components/CodeBlock.vue';
import EmptyState from '@/components/EmptyState.vue';
import Field from '@/components/Field.vue';
import JsonView from '@/components/JsonView.vue';
import PageHeader from '@/components/PageHeader.vue';
import OAuthProvidersCard from '@/components/project/OAuthProvidersCard.vue';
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
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Textarea } from '@/components/ui/textarea';
import { useApi } from '@/composables/useApi';
import { confirm } from '@/composables/useConfirm';
import ProjectLayout from '@/layouts/ProjectLayout.vue';
import { formatDate, formatNumber, timeAgo } from '@/lib/format';
import type { AuthRedirects, EndUser, OAuthProvider, OAuthProviderElsewhere, Project } from '@/types';

const props = defineProps<{
    project: Project;
    users: EndUser[];
    sessions: Record<string, number>;
    providers: OAuthProvider[];
    providers_elsewhere: OAuthProviderElsewhere[];
    callback_url: string;
    redirects: AuthRedirects;
}>();

const api = useApi();
const query = ref('');
const filtered = computed(() => {
    const q = query.value.trim().toLowerCase();
    if (!q) return props.users;
    return props.users.filter((u) => u.email.toLowerCase().includes(q) || String(u.id).toLowerCase().includes(q));
});

const creating = ref(false);
const saving = ref(false);
const form = reactive({ email: '', password: '', data: '' });
const errors = reactive<{ data?: string; form?: string }>({});

function openCreate() {
    Object.assign(form, { email: '', password: '', data: '' });
    errors.data = errors.form = undefined;
    creating.value = true;
}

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
    creating.value = false;
    toast.success(`Created ${res.data.email}`);
    router.reload({ only: ['users'] });
}

function sessionsOf(u: EndUser) {
    return props.sessions[String(u.id)] ?? 0;
}

async function signOut(u: EndUser) {
    const n = sessionsOf(u);
    const ok = await confirm({
        title: `Sign ${u.email} out everywhere?`,
        description: `Ends ${n === 1 ? 'their session' : `all ${n} of their sessions`}, so they have to sign in again on every device. Access tokens already issued keep working until they expire (at most an hour).`,
        confirmText: 'Sign out everywhere',
        destructive: true,
    });
    if (!ok) return;
    const res = await api.del<{ revoked: number }>(`/users/${encodeURIComponent(String(u.id))}/sessions`);
    if (res.error) {
        toast.error('Could not sign the user out', { description: res.error.message });
        return;
    }
    toast.success(`Signed ${u.email} out of ${formatNumber(res.data?.revoked ?? 0)} ${res.data?.revoked === 1 ? 'session' : 'sessions'}`);
    router.reload({ only: ['sessions'] });
}

async function remove(u: EndUser) {
    const ok = await confirm({
        title: `Delete ${u.email}?`,
        description:
            'The user can no longer sign in and their sessions end. Access tokens already issued stay valid until they expire (at most an hour). Their row in the users table is deleted too; rows they own in other tables are not touched.',
        confirmText: 'Delete user',
        destructive: true,
    });
    if (!ok) return;
    const res = await api.del(`/users/${encodeURIComponent(String(u.id))}`);
    if (res.error) {
        toast.error('Could not delete the user', { description: res.error.message });
        return;
    }
    toast.success(`Deleted ${u.email}`);
    router.reload({ only: ['users', 'sessions'] });
}

const authFields = new Set([
    'id',
    'email',
    'data',
    'created_at',
    'last_sign_in_at',
    'email_confirmed_at',
    'has_password',
    'identities',
]);

/** The user's row in the users table (minus the auth fields), plus legacy data when there is any. */
function profileOf(u: EndUser): Record<string, unknown> {
    const out: Record<string, unknown> = {};
    for (const [k, v] of Object.entries(u)) if (!authFields.has(k) && v !== null && v !== '') out[k] = v;
    if (u.data && typeof u.data === 'object' && Object.keys(u.data).length) out.data = u.data;
    return out;
}

function displayName(u: EndUser): string | null {
    const name = u.name ?? [u.first_name, u.last_name].filter(Boolean).join(' ');
    return typeof name === 'string' && name.trim() ? name : null;
}

function avatarOf(u: EndUser): string | null {
    return typeof u.avatar_url === 'string' && /^https?:\/\//.test(u.avatar_url) ? u.avatar_url : null;
}

const endpoints = [
    { method: 'POST', path: 'signup' },
    { method: 'POST', path: 'token' },
    { method: 'POST', path: 'token?grant_type=refresh_token' },
    { method: 'POST', path: 'logout' },
    { method: 'GET', path: 'user' },
    { method: 'GET', path: 'authorize?provider=' },
];

const base = computed(() => `${props.project.api_url}/auth/v1/${props.project.ref}`);
const jsSnippet = `// Sign up and sign in; the session is kept in localStorage and refreshed automatically
await tp.auth.signUp({ email, password, options: { data: { name: 'Ada' } } }) // data fills users columns
const { data, error } = await tp.auth.signInWithPassword({ email, password })

// Every later request carries the user's JWT
const { data: { user } } = await tp.auth.getUser() // user.name, user.avatar_url, ...
await tp.auth.updateUser({ data: { name: 'Ada Lovelace' } })

tp.auth.onAuthStateChange((event, session) => console.log(event, session?.user.email))
await tp.auth.signOut()`;
const curlSnippet = computed(
    () => `curl -X POST '${base.value}/token' \\
  -H "Authorization: Bearer ${props.project.anon_key || 'tp_anon_...'}" \\
  -H "Content-Type: application/json" \\
  -d '{"email":"ada@example.com","password":"correct horse"}'`,
);
</script>

<template>
    <ProjectLayout title="Authentication" width="wide">
        <PageHeader
            title="Users"
            description="The people who sign in to your app. Each has a row in the users table for profile fields; they get a JWT with data:read, data:write and realtime, and your hooks decide what they may actually change."
        >
            <Button @click="openCreate"><Plus /> Add user</Button>
        </PageHeader>

        <div class="grid gap-6 xl:grid-cols-[minmax(0,1fr)_24rem]">
            <section aria-labelledby="users-heading" class="flex min-w-0 flex-col gap-3">
                <div class="flex items-center gap-3">
                    <h2 id="users-heading" class="sr-only">Users</h2>
                    <div class="relative w-full max-w-xs">
                        <Search class="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
                        <Input v-model="query" placeholder="Search by email or id" aria-label="Search users" class="pl-8" />
                    </div>
                    <span class="ml-auto shrink-0 text-xs whitespace-nowrap text-muted-foreground tabular-nums"
                        >{{ formatNumber(users.length) }} users</span
                    >
                    <Button variant="outline" size="sm" as-child>
                        <Link :href="`/project/${project.ref}/editor/users`"><Table2 /> Profile columns</Link>
                    </Button>
                </div>

                <EmptyState
                    v-if="users.length === 0"
                    :icon="Users"
                    title="No users yet"
                    description="Users appear here when they sign up through /auth/v1 or the JS client, or when you add one."
                >
                    <Button variant="outline" @click="openCreate"><Plus /> Add a user</Button>
                </EmptyState>
                <div v-else class="overflow-x-auto rounded-lg border bg-card">
                    <Table>
                        <TableHeader>
                            <TableRow>
                                <TableHead>User</TableHead>
                                <TableHead>Created</TableHead>
                                <TableHead>Last sign in</TableHead>
                                <TableHead>Sessions</TableHead>
                                <TableHead>Sign-in</TableHead>
                                <TableHead>Profile</TableHead>
                                <TableHead class="w-20"><span class="sr-only">Actions</span></TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            <TableRow v-for="u in filtered" :key="u.id">
                                <TableCell>
                                    <div class="flex items-center gap-2.5">
                                        <img
                                            v-if="avatarOf(u)"
                                            :src="avatarOf(u)!"
                                            alt=""
                                            class="size-7 shrink-0 rounded-full border object-cover"
                                            referrerpolicy="no-referrer"
                                        />
                                        <div
                                            v-else
                                            class="flex size-7 shrink-0 items-center justify-center rounded-full border bg-surface-2 text-muted-foreground"
                                        >
                                            <UserRound class="size-3.5" />
                                        </div>
                                        <div class="flex min-w-0 flex-col">
                                            <span v-if="displayName(u)" class="truncate text-foreground">{{
                                                displayName(u)
                                            }}</span>
                                            <span
                                                :class="
                                                    displayName(u)
                                                        ? 'truncate text-xs text-muted-foreground'
                                                        : 'truncate text-foreground'
                                                "
                                            >
                                                {{ u.email }}
                                                <BadgeCheck
                                                    v-if="u.email_confirmed_at"
                                                    class="inline size-3 align-[-2px] text-brand-text"
                                                    aria-label="Email confirmed"
                                                />
                                            </span>
                                            <span class="truncate font-mono text-[10px] text-muted-foreground">{{ u.id }}</span>
                                        </div>
                                    </div>
                                </TableCell>
                                <TableCell class="text-muted-foreground">{{ formatDate(u.created_at) }}</TableCell>
                                <TableCell class="text-muted-foreground">{{ timeAgo(u.last_sign_in_at ?? null) }}</TableCell>
                                <TableCell class="text-muted-foreground tabular-nums">{{ formatNumber(sessionsOf(u)) }}</TableCell>
                                <TableCell>
                                    <div class="flex flex-wrap gap-1">
                                        <span
                                            v-if="u.has_password !== false"
                                            class="rounded border px-1.5 text-[10px] text-muted-foreground"
                                            >password</span
                                        >
                                        <span
                                            v-for="i in u.identities ?? []"
                                            :key="i.provider"
                                            class="rounded border px-1.5 text-[10px] text-muted-foreground"
                                            :title="`${i.email}, linked ${formatDate(i.created_at)}`"
                                            >{{ i.provider }}</span
                                        >
                                    </div>
                                </TableCell>
                                <TableCell>
                                    <Popover v-if="Object.keys(profileOf(u)).length">
                                        <PopoverTrigger as-child>
                                            <button type="button" class="max-w-[14rem] truncate font-mono text-xs text-muted-foreground hover:text-foreground">
                                                {{ JSON.stringify(profileOf(u)) }}
                                            </button>
                                        </PopoverTrigger>
                                        <PopoverContent class="w-96 p-2" align="start">
                                            <JsonView :value="profileOf(u)" max-height="20rem" />
                                        </PopoverContent>
                                    </Popover>
                                    <span v-else class="text-xs text-subtle-foreground">—</span>
                                </TableCell>
                                <TableCell>
                                    <div class="flex items-center justify-end gap-0.5">
                                        <Button
                                            variant="ghost"
                                            size="icon-sm"
                                            :disabled="sessionsOf(u) === 0"
                                            :aria-label="`Sign ${u.email} out everywhere`"
                                            :title="sessionsOf(u) === 0 ? 'No active sessions' : 'Sign out everywhere'"
                                            @click="signOut(u)"
                                        >
                                            <LogOut />
                                        </Button>
                                        <Button variant="ghost" size="icon-sm" :aria-label="`Delete ${u.email}`" title="Delete user" @click="remove(u)">
                                            <Trash2 />
                                        </Button>
                                    </div>
                                </TableCell>
                            </TableRow>
                            <TableRow v-if="filtered.length === 0">
                                <TableCell colspan="7" class="py-8 text-center text-muted-foreground"
                                    >No users match “{{ query }}”.</TableCell
                                >
                            </TableRow>
                        </TableBody>
                    </Table>
                </div>
            </section>

            <div class="flex flex-col gap-6 self-start">
                <OAuthProvidersCard
                    :project="project"
                    :providers="providers"
                    :elsewhere="providers_elsewhere"
                    :callback-url="callback_url"
                    :redirects="redirects"
                />
                <aside class="flex flex-col gap-4 rounded-lg border bg-card p-4">
                    <div>
                        <h2 class="text-sm font-medium">Auth endpoints</h2>
                        <p class="mt-1 text-xs text-muted-foreground">
                            Email and password auth. Access tokens are HS256 JWTs valid for an hour; the refresh token keeps a session going until it goes unused
                            for 30 days.
                        </p>
                    </div>
                    <ul class="flex flex-col gap-1.5 font-mono text-xs">
                        <li v-for="e in endpoints" :key="e.path" class="grid grid-cols-[2.5rem_minmax(0,1fr)] gap-2">
                            <span :class="e.method === 'GET' ? 'text-info' : 'text-brand-text'">{{ e.method }}</span>
                            <span class="truncate" :title="`/auth/v1/${project.ref}/${e.path}`"
                                >/auth/v1/{{ project.ref }}/{{ e.path }}</span
                            >
                        </li>
                    </ul>
                    <Tabs default-value="js">
                        <TabsList>
                            <TabsTrigger value="js">JS client</TabsTrigger>
                            <TabsTrigger value="curl">curl</TabsTrigger>
                        </TabsList>
                        <TabsContent value="js" class="mt-3"><CodeBlock :code="jsSnippet" language="typescript" bare /></TabsContent>
                        <TabsContent value="curl" class="mt-3"><CodeBlock :code="curlSnippet" language="bash" bare /></TabsContent>
                    </Tabs>
                    <Link href="/docs/auth" class="text-xs text-brand-text hover:underline">Auth guide →</Link>
                </aside>
            </div>
        </div>

        <Dialog v-model:open="creating">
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
                        <Textarea
                            id="user-data"
                            v-model="form.data"
                            rows="3"
                            class="font-mono text-xs"
                            placeholder='{"name": "Ada"}'
                        />
                    </Field>
                    <p v-if="errors.form" class="text-sm text-destructive" role="alert">{{ errors.form }}</p>
                    <DialogFooter>
                        <Button type="button" variant="outline" @click="creating = false">Cancel</Button>
                        <Button type="submit" :disabled="saving">
                            <Loader2 v-if="saving" class="animate-spin" />
                            Add user
                        </Button>
                    </DialogFooter>
                </form>
            </DialogContent>
        </Dialog>
    </ProjectLayout>
</template>
