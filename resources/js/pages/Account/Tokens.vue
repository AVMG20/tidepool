<script setup lang="ts">
import { router, useForm } from '@inertiajs/vue3';
import { Bot, KeyRound, Loader2, Plus, Trash2 } from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import { toast } from 'vue-sonner';
import CodeBlock from '@/components/CodeBlock.vue';
import EmptyState from '@/components/EmptyState.vue';
import Field from '@/components/Field.vue';
import OneTimeSecret from '@/components/OneTimeSecret.vue';
import PageHeader from '@/components/PageHeader.vue';
import ScopePicker from '@/components/ScopePicker.vue';
import { Badge } from '@/components/ui/badge';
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
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { confirm } from '@/composables/useConfirm';
import { useFlash } from '@/composables/useFlash';
import AppLayout from '@/layouts/AppLayout.vue';
import { formatDate, timeAgo } from '@/lib/format';
import { claudeMcp } from '@/lib/snippets';
import type { Token } from '@/types';

const props = defineProps<{ tokens: Token[]; scopes: string[] }>();

const { token: flashedToken } = useFlash();
const secret = ref<string | null>(null);
watch(
    flashedToken,
    (t) => {
        if (t) secret.value = t;
    },
    { immediate: true },
);

const creating = ref(false);
const form = useForm<{ name: string; scopes: string[]; expires: string }>({
    name: '',
    scopes: [...props.scopes],
    expires: '',
});

function openCreate() {
    form.reset();
    form.clearErrors();
    form.scopes = [...props.scopes];
    creating.value = true;
}

function submit() {
    form.clearErrors();
    if (!form.name.trim()) {
        form.setError('name', 'Give the token a name, such as "Claude Code on my laptop".');
        return;
    }
    form.transform((data) => ({
        name: data.name,
        scopes: data.scopes,
        expires_at: data.expires ? new Date(`${data.expires}T23:59:59`).toISOString() : null,
    })).post('/account/tokens', {
        preserveScroll: true,
        onSuccess: () => {
            creating.value = false;
        },
        onError: (errors) => {
            if (!errors.name) toast.error(Object.values(errors)[0] ?? 'Could not create the token');
        },
    });
}

async function revoke(t: Token) {
    const ok = await confirm({
        title: `Revoke “${t.name}”?`,
        description: 'Agents and scripts using this token lose access immediately. This cannot be undone.',
        confirmText: 'Revoke token',
        destructive: true,
    });
    if (!ok) return;
    router.delete(`/account/tokens/${t.id}`, {
        preserveScroll: true,
        onError: () => toast.error('Could not revoke the token'),
    });
}

const origin = computed(() => (typeof window === 'undefined' ? '' : window.location.origin));
const minDate = new Date(Date.now() + 86400000).toISOString().slice(0, 10);

function expired(t: Token) {
    return !!t.expires_at && new Date(t.expires_at).getTime() < Date.now();
}
</script>

<template>
    <AppLayout title="Account tokens">
        <PageHeader
            title="Account tokens"
            description="Personal access tokens act as you across all of your projects. Give one to an AI agent so it can create projects, change schemas and deploy functions."
        >
            <Button @click="openCreate"><Plus /> New token</Button>
        </PageHeader>

        <OneTimeSecret
            v-if="secret"
            :value="secret"
            title="Copy your new account token"
            description="It is shown only once. Anyone holding it can manage all of your projects, so keep it out of source control."
        />

        <div class="grid gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]">
            <section aria-labelledby="tokens-heading" class="min-w-0">
                <h2 id="tokens-heading" class="sr-only">Your tokens</h2>
                <EmptyState
                    v-if="tokens.length === 0"
                    :icon="KeyRound"
                    title="No account tokens"
                    description="Create a token to let an agent or script use the management API and the account MCP server."
                >
                    <Button variant="outline" @click="openCreate"><Plus /> Create a token</Button>
                </EmptyState>
                <div v-else class="overflow-hidden rounded-lg border bg-card">
                    <Table>
                        <TableHeader>
                            <TableRow>
                                <TableHead>Name</TableHead>
                                <TableHead>Scopes</TableHead>
                                <TableHead>Last used</TableHead>
                                <TableHead>Expires</TableHead>
                                <TableHead class="w-10"><span class="sr-only">Actions</span></TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            <TableRow v-for="t in tokens" :key="t.id">
                                <TableCell>
                                    <div class="flex flex-col">
                                        <span class="font-medium text-foreground">{{ t.name }}</span>
                                        <span class="font-mono text-[11px] text-muted-foreground">{{ t.prefix }}…</span>
                                    </div>
                                </TableCell>
                                <TableCell>
                                    <div class="flex flex-wrap gap-1">
                                        <Badge v-for="s in t.scopes ?? []" :key="s" variant="secondary" class="font-mono">{{ s }}</Badge>
                                    </div>
                                </TableCell>
                                <TableCell class="text-muted-foreground">{{ timeAgo(t.last_used_at) }}</TableCell>
                                <TableCell>
                                    <Badge v-if="expired(t)" variant="destructive">Expired</Badge>
                                    <span v-else class="text-muted-foreground">{{ t.expires_at ? formatDate(t.expires_at, false) : 'Never' }}</span>
                                </TableCell>
                                <TableCell>
                                    <Button variant="ghost" size="icon-sm" :aria-label="`Revoke ${t.name}`" @click="revoke(t)">
                                        <Trash2 />
                                    </Button>
                                </TableCell>
                            </TableRow>
                        </TableBody>
                    </Table>
                </div>
            </section>

            <aside class="flex flex-col gap-4 rounded-lg border bg-card p-4">
                <div class="flex items-center gap-2">
                    <Bot class="size-4 text-brand-text" />
                    <h2 class="text-sm font-medium">Using a token with an agent</h2>
                </div>
                <p class="text-xs leading-5 text-muted-foreground">
                    An account token holds every project scope on each of your projects, plus the
                    <code class="font-mono">projects:*</code> scopes you pick. Connect it to the account MCP server to
                    work across projects:
                </p>
                <CodeBlock :code="claudeMcp(`${origin}/mcp`, 'tp_pat_...')" language="bash" title="Claude Code" wrap />
                <p class="text-xs leading-5 text-muted-foreground">
                    Or call the management API at <code class="font-mono text-foreground">{{ origin }}/api/v1</code> with
                    <code class="font-mono">Authorization: Bearer tp_pat_...</code>.
                </p>
                <Link href="/docs/tokens" class="text-xs text-brand-text hover:underline">Tokens & scopes reference →</Link>
            </aside>
        </div>

        <Dialog v-model:open="creating">
            <DialogContent class="sm:max-w-lg">
                <form novalidate class="flex flex-col gap-5" @submit.prevent="submit">
                    <DialogHeader>
                        <DialogTitle>New account token</DialogTitle>
                        <DialogDescription>Name it after where it will live, like “Claude Code laptop”.</DialogDescription>
                    </DialogHeader>
                    <Field label="Name" for="token-name" :error="form.errors.name">
                        <Input id="token-name" v-model="form.name" maxlength="100" placeholder="Claude Code laptop" required autofocus />
                    </Field>
                    <div class="flex flex-col gap-1.5">
                        <ScopePicker v-model="form.scopes" :scopes="scopes" id-prefix="account-scope" />
                        <p v-if="form.errors.scopes" class="text-xs text-destructive">{{ form.errors.scopes }}</p>
                        <p class="text-xs text-muted-foreground">
                            Project scopes (data, schema, SQL, functions…) are always included for your own projects.
                        </p>
                    </div>
                    <Field label="Expires" for="token-expires" optional hint="Leave empty for a token that never expires." :error="(form.errors as Record<string, string>).expires_at">
                        <Input id="token-expires" v-model="form.expires" type="date" :min="minDate" class="w-48" />
                    </Field>
                    <DialogFooter>
                        <Button type="button" variant="outline" @click="creating = false">Cancel</Button>
                        <Button type="submit" :disabled="form.processing">
                            <Loader2 v-if="form.processing" class="animate-spin" />
                            Create token
                        </Button>
                    </DialogFooter>
                </form>
            </DialogContent>
        </Dialog>
    </AppLayout>
</template>
