<script setup lang="ts">
import { usePage } from '@inertiajs/vue3';
import { Check, Copy, MoreHorizontal, Plus, Search, Shield, Ticket, Trash2, Users } from '@lucide/vue';
import { computed, ref } from 'vue';
import { toast } from 'vue-sonner';
import BackupsCard from '@/components/admin/BackupsCard.vue';
import EditLimitsDialog from '@/components/admin/EditLimitsDialog.vue';
import NewInviteDialog from '@/components/admin/NewInviteDialog.vue';
import RegistrationCard from '@/components/admin/RegistrationCard.vue';
import UsageBar from '@/components/admin/UsageBar.vue';
import EmptyState from '@/components/EmptyState.vue';
import PageHeader from '@/components/PageHeader.vue';
import StatCard from '@/components/StatCard.vue';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Input } from '@/components/ui/input';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { confirm } from '@/composables/useConfirm';
import { useCopy } from '@/composables/useCopy';
import { webJson } from '@/composables/useWebJson';
import AppLayout from '@/layouts/AppLayout.vue';
import { formatBytes, formatDate, formatNumber, timeAgo } from '@/lib/format';
import type { AdminUser, BackupSettings, Invite, RegistrationMode, SharedProps } from '@/types';

const props = defineProps<{
    settings: { registration: RegistrationMode; backups: BackupSettings };
    users: AdminUser[];
    invites: Invite[];
    backups: { count: number; bytes: number };
}>();

const page = usePage<SharedProps>();
const me = computed(() => page.props.auth?.user?.id);

const registration = ref<RegistrationMode>(props.settings.registration);
const backupSettings = ref<BackupSettings>({ ...props.settings.backups });
const users = ref<AdminUser[]>([...props.users]);
const invites = ref<Invite[]>([...props.invites]);

const query = ref('');
const filteredUsers = computed(() => {
    const q = query.value.trim().toLowerCase();
    if (!q) return users.value;
    return users.value.filter((u) => u.email.toLowerCase().includes(q) || u.name.toLowerCase().includes(q));
});

const totals = computed(() => ({
    users: users.value.length,
    projects: users.value.reduce((n, u) => n + u.projects, 0),
    bytes: users.value.reduce((n, u) => n + u.usage_bytes, 0),
    nearQuota: users.value.filter((u) => u.quota_bytes > 0 && u.usage_bytes / u.quota_bytes >= 0.8).length,
}));

const inviting = ref(false);
const editing = ref<AdminUser | null>(null);
const editOpen = ref(false);
const { copy } = useCopy();
const copiedId = ref<number | null>(null);

function copyInvite(inv: Invite) {
    void copy(inv.url, 'Invite link copied');
    copiedId.value = inv.id;
    setTimeout(() => copiedId.value === inv.id && (copiedId.value = null), 1500);
}

function inviteState(inv: Invite): { label: string; variant: 'default' | 'secondary' | 'destructive' | 'warning' } {
    if (inv.expires_at && new Date(inv.expires_at).getTime() < Date.now()) return { label: 'Expired', variant: 'secondary' };
    if (inv.max_uses !== null && inv.uses >= inv.max_uses) return { label: 'Used up', variant: 'secondary' };
    return { label: 'Active', variant: 'default' };
}

async function revokeInvite(inv: Invite) {
    const ok = await confirm({
        title: 'Revoke this invite?',
        description: `${inv.email ? `The link for ${inv.email}` : 'The link'} stops working right away. Accounts already created with it stay.`,
        confirmText: 'Revoke invite',
        destructive: true,
    });
    if (!ok) return;
    const res = await webJson<null>('DELETE', `/admin/invites/${inv.id}`);
    if (res.error) {
        toast.error(res.error.message);
        return;
    }
    invites.value = invites.value.filter((i) => i.id !== inv.id);
    toast.success('Invite revoked');
}

function editLimits(u: AdminUser) {
    editing.value = u;
    editOpen.value = true;
}

function replaceUser(u: AdminUser) {
    users.value = users.value.map((x) => (x.id === u.id ? u : x));
}

async function deleteUser(u: AdminUser) {
    const ok = await confirm({
        title: `Delete ${u.name || u.email}?`,
        description: `This removes the account and all ${u.projects} of its project${u.projects === 1 ? '' : 's'}, including their databases and stored files. It can't be undone.`,
        confirmText: 'Delete user',
        destructive: true,
        typeToConfirm: u.email,
    });
    if (!ok) return;
    const res = await webJson<null>('DELETE', `/admin/users/${u.id}`);
    if (res.error) {
        toast.error(res.error.message);
        return;
    }
    users.value = users.value.filter((x) => x.id !== u.id);
    toast.success(`${u.email} was deleted`);
}

function usageTone(u: AdminUser) {
    if (u.quota_bytes <= 0) return 'text-muted-foreground';
    const r = u.usage_bytes / u.quota_bytes;
    return r >= 1 ? 'text-destructive' : r >= 0.8 ? 'text-warning' : 'text-muted-foreground';
}
</script>

<template>
    <AppLayout title="Admin">
        <PageHeader title="Admin" description="Manage who can sign up, hand out invites and set per-user limits for this install.">
            <template #eyebrow><span class="inline-flex items-center gap-1.5"><Shield class="size-3" /> Install settings</span></template>
        </PageHeader>

        <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
            <StatCard label="Users" :value="formatNumber(totals.users)" :icon="Users" />
            <StatCard label="Projects" :value="formatNumber(totals.projects)" />
            <StatCard label="Storage used" :value="formatBytes(totals.bytes)" hint="Database files plus stored objects" />
            <StatCard
                label="Near quota"
                :value="formatNumber(totals.nearQuota)"
                :hint="totals.nearQuota ? 'Users at 80% or more of their quota' : 'Nobody is close to their quota'"
            />
        </div>

        <RegistrationCard v-model="registration" />

        <BackupsCard v-model="backupSettings" :usage="backups" />

        <!-- Invites -->
        <section class="flex flex-col gap-3 rounded-xl border bg-card p-5" aria-labelledby="invites-heading">
            <div class="flex flex-wrap items-start justify-between gap-3">
                <div>
                    <h2 id="invites-heading" class="text-sm font-semibold">Invites</h2>
                    <p class="text-sm text-muted-foreground">
                        Links that let someone register.
                        <template v-if="registration === 'closed'">
                            Registration is closed, so invites can't be used until you switch to invite only.
                        </template>
                    </p>
                </div>
                <Button size="sm" @click="inviting = true"><Plus /> New invite</Button>
            </div>

            <EmptyState
                v-if="invites.length === 0"
                compact
                :icon="Ticket"
                title="No invites yet"
                description="Create an invite link and send it to the person you want to add."
            />
            <div v-else class="overflow-x-auto rounded-lg border">
                <table class="w-full text-sm">
                    <thead class="bg-surface text-left text-xs text-muted-foreground">
                        <tr>
                            <th class="px-3 py-2 font-medium">Link</th>
                            <th class="px-3 py-2 font-medium">For</th>
                            <th class="px-3 py-2 font-medium">Uses</th>
                            <th class="px-3 py-2 font-medium">Expires</th>
                            <th class="px-3 py-2 font-medium">Created</th>
                            <th class="px-3 py-2"><span class="sr-only">Actions</span></th>
                        </tr>
                    </thead>
                    <tbody class="divide-y">
                        <tr v-for="inv in invites" :key="inv.id" class="hover:bg-accent/30">
                            <td class="max-w-[18rem] px-3 py-2">
                                <div class="flex items-center gap-2">
                                    <Badge :variant="inviteState(inv).variant">{{ inviteState(inv).label }}</Badge>
                                    <button
                                        type="button"
                                        class="flex min-w-0 items-center gap-1.5 font-mono text-xs text-muted-foreground hover:text-foreground"
                                        :aria-label="`Copy invite link ${inv.url}`"
                                        @click="copyInvite(inv)"
                                    >
                                        <span class="truncate">…{{ inv.token.slice(-8) }}</span>
                                        <component :is="copiedId === inv.id ? Check : Copy" class="size-3 shrink-0" />
                                    </button>
                                </div>
                            </td>
                            <td class="px-3 py-2 text-muted-foreground">{{ inv.email ?? 'Anyone with the link' }}</td>
                            <td class="px-3 py-2 tabular-nums">{{ inv.uses }} / {{ inv.max_uses ?? '∞' }}</td>
                            <td class="px-3 py-2 text-muted-foreground">{{ inv.expires_at ? formatDate(inv.expires_at, false) : 'Never' }}</td>
                            <td class="px-3 py-2 text-muted-foreground">{{ timeAgo(inv.created_at) }}</td>
                            <td class="px-3 py-2 text-right">
                                <Button variant="ghost" size="icon-sm" :aria-label="`Revoke invite …${inv.token.slice(-8)}`" @click="revokeInvite(inv)">
                                    <Trash2 />
                                </Button>
                            </td>
                        </tr>
                    </tbody>
                </table>
            </div>
        </section>

        <!-- Users -->
        <section class="flex flex-col gap-3 rounded-xl border bg-card p-5" aria-labelledby="users-heading">
            <div class="flex flex-wrap items-start justify-between gap-3">
                <div>
                    <h2 id="users-heading" class="text-sm font-semibold">Users</h2>
                    <p class="text-sm text-muted-foreground">
                        Storage counts database files plus stored objects. Past the quota, uploads and writes fail with
                        <code class="font-mono text-xs">507 quota_exceeded</code>.
                    </p>
                </div>
                <div class="relative w-full max-w-xs">
                    <Search class="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
                    <Input v-model="query" placeholder="Search users" aria-label="Search users" class="pl-8" />
                </div>
            </div>

            <div class="relative overflow-x-auto rounded-lg border">
                <table class="w-full min-w-[44rem] text-sm">
                    <thead class="bg-surface text-left text-xs text-muted-foreground">
                        <tr>
                            <th class="px-3 py-2 font-medium">User</th>
                            <th class="px-3 py-2 font-medium">Projects</th>
                            <th class="w-56 px-3 py-2 font-medium">Storage</th>
                            <th class="px-3 py-2 font-medium">Joined</th>
                            <th class="px-3 py-2"><span class="sr-only">Actions</span></th>
                        </tr>
                    </thead>
                    <tbody class="divide-y">
                        <tr v-for="u in filteredUsers" :key="u.id" class="hover:bg-accent/30">
                            <td class="px-3 py-2.5">
                                <div class="flex min-w-0 flex-col">
                                    <span class="flex items-center gap-2 truncate font-medium">
                                        {{ u.name || '—' }}
                                        <Badge v-if="u.is_admin" variant="info">admin</Badge>
                                        <Badge v-if="u.id === me" variant="secondary">you</Badge>
                                    </span>
                                    <span class="truncate text-xs text-muted-foreground">{{ u.email }}</span>
                                </div>
                            </td>
                            <td class="px-3 py-2.5">
                                <div class="flex w-24 flex-col gap-1">
                                    <span class="text-xs tabular-nums">{{ u.projects }} / {{ u.max_projects }}</span>
                                    <UsageBar :value="u.projects" :max="u.max_projects" :label="`Projects used by ${u.email}`" />
                                </div>
                            </td>
                            <td class="px-3 py-2.5">
                                <div class="flex flex-col gap-1">
                                    <span :class="['text-xs tabular-nums', usageTone(u)]">
                                        {{ formatBytes(u.usage_bytes) }} of {{ formatBytes(u.quota_bytes) }}
                                    </span>
                                    <UsageBar :value="u.usage_bytes" :max="u.quota_bytes" :label="`Storage used by ${u.email}`" />
                                </div>
                            </td>
                            <td class="px-3 py-2.5 text-muted-foreground">{{ formatDate(u.created_at, false) }}</td>
                            <td class="px-3 py-2.5 text-right">
                                <DropdownMenu>
                                    <DropdownMenuTrigger as-child>
                                        <Button variant="ghost" size="icon-sm" :aria-label="`Actions for ${u.email}`"><MoreHorizontal /></Button>
                                    </DropdownMenuTrigger>
                                    <DropdownMenuContent align="end">
                                        <DropdownMenuItem @select="editLimits(u)">Edit limits</DropdownMenuItem>
                                        <DropdownMenuSeparator />
                                        <Tooltip v-if="u.id === me">
                                            <TooltipTrigger as-child>
                                                <div>
                                                    <DropdownMenuItem disabled class="text-destructive">
                                                        <Trash2 /> Delete user
                                                    </DropdownMenuItem>
                                                </div>
                                            </TooltipTrigger>
                                            <TooltipContent side="left">You can't delete your own account here</TooltipContent>
                                        </Tooltip>
                                        <DropdownMenuItem v-else class="text-destructive focus:text-destructive" @select="deleteUser(u)">
                                            <Trash2 /> Delete user
                                        </DropdownMenuItem>
                                    </DropdownMenuContent>
                                </DropdownMenu>
                            </td>
                        </tr>
                        <tr v-if="filteredUsers.length === 0">
                            <td colspan="5" class="px-3 py-8 text-center text-sm text-muted-foreground">No users match “{{ query }}”.</td>
                        </tr>
                    </tbody>
                </table>
            </div>
        </section>

        <NewInviteDialog v-model:open="inviting" @created="(inv) => invites.unshift(inv)" />
        <EditLimitsDialog v-model:open="editOpen" :user="editing" @saved="replaceUser" />
    </AppLayout>
</template>
