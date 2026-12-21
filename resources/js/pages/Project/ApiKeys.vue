<script setup lang="ts">
import { router } from '@inertiajs/vue3';
import { KeyRound, Loader2, Plus, ShieldAlert, Trash2 } from '@lucide/vue';
import { computed, reactive, ref } from 'vue';
import { toast } from 'vue-sonner';
import CopyField from '@/components/CopyField.vue';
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
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { useApi } from '@/composables/useApi';
import { confirm } from '@/composables/useConfirm';
import ProjectLayout from '@/layouts/ProjectLayout.vue';
import { formatDate, timeAgo } from '@/lib/format';
import { ANON_ALLOWED_SCOPES, ANON_SCOPES } from '@/lib/scopes';
import type { Project, Token } from '@/types';

const props = defineProps<{ project: Project; tokens: Token[]; scopes: string[] }>();

const api = useApi();

const anon = computed(() => props.tokens.find((t) => t.role === 'anon' && t.plaintext === props.project.anon_key));
const others = computed(() => props.tokens.filter((t) => t !== anon.value));

const creating = ref(false);
const saving = ref(false);
const secret = ref<string | null>(null);
const form = reactive({ name: '', role: 'service' as 'service' | 'anon', scopes: [] as string[], expires: '' });
const error = ref<string | null>(null);
const minDate = new Date(Date.now() + 86400000).toISOString().slice(0, 10);

function openCreate() {
    Object.assign(form, { name: '', role: 'service', scopes: [...props.scopes], expires: '' });
    error.value = null;
    creating.value = true;
}

function setRole(role: unknown) {
    form.role = role === 'anon' ? 'anon' : 'service';
    form.scopes = form.role === 'anon' ? props.scopes.filter((s) => ANON_SCOPES.includes(s)) : [...props.scopes];
}

async function submit() {
    if (!form.name.trim()) {
        error.value = 'Give the key a name, such as "Production server".';
        return;
    }
    if (!form.scopes.length) {
        error.value = 'Pick at least one scope.';
        return;
    }
    saving.value = true;
    error.value = null;
    const res = await api.post<{ token: Token; secret: string }>('/tokens', {
        name: form.name.trim(),
        role: form.role,
        scopes: form.scopes,
        expires_at: form.expires ? new Date(`${form.expires}T23:59:59`).toISOString() : null,
    });
    saving.value = false;
    if (res.error) {
        error.value = res.error.message;
        return;
    }
    creating.value = false;
    secret.value = res.data.secret;
    toast.success(`Created ${res.data.token.name}`);
    router.reload({ only: ['tokens'] });
}

async function revoke(t: Token) {
    const ok = await confirm({
        title: `Revoke “${t.name}”?`,
        description:
            t.role === 'anon'
                ? 'Apps using this publishable key will stop working until you ship a new one.'
                : 'Servers and agents using this key lose access immediately. This cannot be undone.',
        confirmText: 'Revoke key',
        destructive: true,
    });
    if (!ok) return;
    const res = await api.del(`/tokens/${t.id}`);
    if (res.error) {
        toast.error('Could not revoke the key', { description: res.error.message });
        return;
    }
    toast.success(`Revoked ${t.name}`);
    router.reload({ only: ['tokens'] });
}

function expired(t: Token) {
    return !!t.expires_at && new Date(t.expires_at).getTime() < Date.now();
}
</script>

<template>
    <ProjectLayout title="API keys">
        <PageHeader
            title="API keys"
            description="Keys grant coarse scopes. Fine-grained rules belong in Go function hooks, which run on every write no matter which key made it."
        >
            <Button @click="openCreate"><Plus /> New key</Button>
        </PageHeader>

        <OneTimeSecret
            v-if="secret"
            :value="secret"
            title="Copy your new key now"
            description="Service keys are stored as a hash and never shown again. Keep them on servers and in agent configs."
        />

        <section aria-labelledby="anon-heading" class="flex flex-col gap-3 rounded-lg border bg-card p-4">
            <div class="flex flex-wrap items-center gap-2">
                <h2 id="anon-heading" class="text-sm font-medium">Anon key</h2>
                <Badge>publishable</Badge>
                <Badge v-for="s in anon?.scopes ?? ANON_SCOPES" :key="s" variant="secondary" class="font-mono">{{ s }}</Badge>
            </div>
            <CopyField :value="project.anon_key || 'No anon key yet'" label="Key" />
            <p class="text-xs text-muted-foreground">
                Safe to ship in browsers and mobile apps. With it, anyone can read rows and subscribe to realtime;
                signed-in end users also get <code class="font-mono">data:write</code> through their JWT, filtered by
                your hooks.
            </p>
        </section>

        <section aria-labelledby="keys-heading" class="flex flex-col gap-3">
            <div class="flex items-center justify-between">
                <h2 id="keys-heading" class="text-sm font-medium">Project keys</h2>
                <span class="text-xs text-muted-foreground">{{ others.length }} {{ others.length === 1 ? 'key' : 'keys' }}</span>
            </div>
            <EmptyState
                v-if="others.length === 0"
                :icon="KeyRound"
                title="No other keys"
                description="Create service keys for servers, CI and agents, each with just the scopes it needs."
            >
                <Button variant="outline" @click="openCreate"><Plus /> Create a key</Button>
            </EmptyState>
            <div v-else class="overflow-x-auto rounded-lg border bg-card">
                <Table>
                    <TableHeader>
                        <TableRow>
                            <TableHead>Name</TableHead>
                            <TableHead>Role</TableHead>
                            <TableHead>Scopes</TableHead>
                            <TableHead>Last used</TableHead>
                            <TableHead>Expires</TableHead>
                            <TableHead class="w-10"><span class="sr-only">Actions</span></TableHead>
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        <TableRow v-for="t in others" :key="t.id">
                            <TableCell>
                                <div class="flex flex-col">
                                    <span class="font-medium text-foreground">{{ t.name }}</span>
                                    <span class="font-mono text-[11px] text-muted-foreground">{{ t.prefix }}…</span>
                                </div>
                            </TableCell>
                            <TableCell>
                                <Badge :variant="t.role === 'service' ? 'warning' : 'default'">{{ t.role }}</Badge>
                            </TableCell>
                            <TableCell class="whitespace-normal">
                                <span v-if="t.role === 'service' && (t.scopes?.length ?? 0) === scopes.length" class="text-xs text-muted-foreground">
                                    All scopes
                                </span>
                                <div v-else class="flex max-w-md flex-wrap gap-1">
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

        <Dialog v-model:open="creating">
            <DialogContent class="max-h-[90vh] overflow-y-auto sm:max-w-xl">
                <form novalidate class="flex flex-col gap-5" @submit.prevent="submit">
                    <DialogHeader>
                        <DialogTitle>New project key</DialogTitle>
                        <DialogDescription>Give each server or agent its own key so you can revoke it on its own.</DialogDescription>
                    </DialogHeader>
                    <Field label="Name" for="key-name">
                        <Input id="key-name" v-model="form.name" maxlength="100" placeholder="Production API server" required autofocus />
                    </Field>
                    <fieldset class="flex flex-col gap-2">
                        <legend class="mb-1.5 text-xs font-medium text-muted-foreground">Role</legend>
                        <RadioGroup :model-value="form.role" class="grid gap-2 sm:grid-cols-2" @update:model-value="setRole">
                            <label
                                v-for="r in [
                                    { value: 'service', title: 'Service', body: 'Secret. Acts with full access within its scopes. Server-side only.' },
                                    { value: 'anon', title: 'Anon', body: 'Publishable. Fine to embed in apps; keep its scopes small.' },
                                ]"
                                :key="r.value"
                                :for="`role-${r.value}`"
                                class="flex cursor-pointer gap-3 rounded-md border bg-surface-2 p-3 hover:bg-accent has-[[data-state=checked]]:border-brand/50"
                            >
                                <RadioGroupItem :id="`role-${r.value}`" :value="r.value" class="mt-0.5" />
                                <span class="flex flex-col gap-0.5">
                                    <span class="text-sm font-medium">{{ r.title }}</span>
                                    <span class="text-xs text-muted-foreground">{{ r.body }}</span>
                                </span>
                            </label>
                        </RadioGroup>
                    </fieldset>
                    <ScopePicker
                        v-model="form.scopes"
                        :scopes="scopes"
                        :allowed="form.role === 'anon' ? ANON_ALLOWED_SCOPES : undefined"
                        id-prefix="key-scope"
                    />
                    <p v-if="form.role === 'anon'" class="flex items-start gap-2 text-xs text-muted-foreground">
                        <ShieldAlert class="mt-px size-3.5 shrink-0" />
                        Anon keys are public, so they can only read, write rows and use realtime. Your hooks still decide what each caller may change.
                    </p>
                    <Field label="Expires" for="key-expires" optional hint="Leave empty for a key that never expires.">
                        <Input id="key-expires" v-model="form.expires" type="date" :min="minDate" class="w-48" />
                    </Field>
                    <p v-if="error" class="text-sm text-destructive" role="alert">{{ error }}</p>
                    <DialogFooter>
                        <Button type="button" variant="outline" @click="creating = false">Cancel</Button>
                        <Button type="submit" :disabled="saving">
                            <Loader2 v-if="saving" class="animate-spin" />
                            Create key
                        </Button>
                    </DialogFooter>
                </form>
            </DialogContent>
        </Dialog>
    </ProjectLayout>
</template>
