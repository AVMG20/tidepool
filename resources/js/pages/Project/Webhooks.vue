<script setup lang="ts">
import { router } from '@inertiajs/vue3';
import { Loader2, MoreHorizontal, Pencil, Plus, RefreshCw, Send, Trash2, Webhook as WebhookIcon } from '@lucide/vue';
import { useDocumentVisibility, useIntervalFn } from '@vueuse/core';
import { computed, ref, watch } from 'vue';
import { toast } from 'vue-sonner';
import CodeBlock from '@/components/CodeBlock.vue';
import EmptyState from '@/components/EmptyState.vue';
import PageHeader from '@/components/PageHeader.vue';
import DeliverySheet from '@/components/webhooks/DeliverySheet.vue';
import StatusBadge from '@/components/webhooks/StatusBadge.vue';
import WebhookSheet from '@/components/webhooks/WebhookSheet.vue';
import { Button } from '@/components/ui/button';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import { useApi } from '@/composables/useApi';
import { confirm } from '@/composables/useConfirm';
import ProjectLayout from '@/layouts/ProjectLayout.vue';
import { formatDuration, timeAgo } from '@/lib/format';
import type { Webhook, WebhookDelivery } from '@/types';

const props = defineProps<{
    webhooks: Webhook[] | null;
    deliveries: WebhookDelivery[] | null;
    tables: string[] | null;
}>();

const api = useApi();
const webhooks = computed(() => props.webhooks ?? []);
const tables = computed(() => props.tables ?? []);
const byId = computed(() => new Map(webhooks.value.map((w) => [w.id, w])));

// ---- Create / edit -------------------------------------------------------------

const sheetOpen = ref(false);
const editing = ref<Webhook | null>(null);
function openNew() {
    editing.value = null;
    sheetOpen.value = true;
}
function openEdit(w: Webhook) {
    editing.value = w;
    sheetOpen.value = true;
}
function onSaved(w: Webhook) {
    toast.success(editing.value ? 'Webhook saved' : `Webhook ${w.name || w.url} created`);
    router.reload({ only: ['webhooks', 'deliveries'] });
}

const toggling = ref<number | null>(null);
async function setEnabled(w: Webhook, enabled: boolean) {
    toggling.value = w.id;
    const res = await api.patch<Webhook>(`/webhooks/${w.id}`, { enabled });
    toggling.value = null;
    if (res.error) {
        toast.error('Could not update the webhook', { description: res.error.message });
        return;
    }
    toast.success(enabled ? 'Webhook enabled' : 'Webhook paused');
    router.reload({ only: ['webhooks'] });
}

async function remove(w: Webhook) {
    const ok = await confirm({
        title: `Delete ${w.name || 'this webhook'}?`,
        description: 'Tidepool stops sending changes to this endpoint and deletes its delivery log.',
        confirmText: 'Delete webhook',
        destructive: true,
    });
    if (!ok) return;
    const res = await api.del(`/webhooks/${w.id}`);
    if (res.error) {
        toast.error('Could not delete the webhook', { description: res.error.message });
        return;
    }
    toast.success('Webhook deleted');
    if (filter.value === String(w.id)) filter.value = 'all';
    router.reload({ only: ['webhooks', 'deliveries'] });
}

const testing = ref<number | null>(null);
async function sendTest(w: Webhook) {
    testing.value = w.id;
    const res = await api.post<WebhookDelivery>(`/webhooks/${w.id}/test`);
    testing.value = null;
    if (res.error) {
        toast.error('Test delivery failed', { description: res.error.message });
        return;
    }
    const d = res.data;
    if (d && d.status_code && d.status_code >= 200 && d.status_code < 300) {
        toast.success(`Test delivered: ${d.status_code}`, { description: `${w.url} answered in ${formatDuration(d.duration_ms)}` });
    } else if (d) {
        toast.error(`Test delivery ${d.status_code ? `answered ${d.status_code}` : 'failed'}`, {
            description: d.error ?? undefined,
        });
    }
    await refreshDeliveries();
    if (d?.id) {
        const found = deliveries.value.find((x) => x.id === d.id);
        if (found) openDelivery(found);
    }
}

// ---- Deliveries ----------------------------------------------------------------------

const filter = ref<string>('all');
const ownDeliveries = ref<WebhookDelivery[] | null>(null);
const loadingDeliveries = ref(false);
const deliveries = computed(() => (filter.value === 'all' ? (props.deliveries ?? []) : (ownDeliveries.value ?? [])));

async function refreshDeliveries() {
    if (filter.value === 'all') {
        await new Promise<void>((resolve) =>
            router.reload({ only: ['deliveries'], onFinish: () => resolve() }),
        );
        return;
    }
    loadingDeliveries.value = ownDeliveries.value === null;
    const res = await api.get<WebhookDelivery[]>(`/webhooks/${filter.value}/deliveries`);
    loadingDeliveries.value = false;
    if (res.error) {
        toast.error('Could not load deliveries', { description: res.error.message });
        return;
    }
    ownDeliveries.value = res.data ?? [];
}

watch(filter, () => {
    ownDeliveries.value = null;
    if (filter.value !== 'all') void refreshDeliveries();
});

// Poll while the tab is visible so new deliveries and retries show up.
const visibility = useDocumentVisibility();
const { pause, resume } = useIntervalFn(
    () => {
        if (!detailOpen.value && !sheetOpen.value && webhooks.value.length) void refreshDeliveries();
    },
    5000,
);
watch(visibility, (v) => (v === 'visible' ? resume() : pause()), { immediate: true });

const detail = ref<WebhookDelivery | null>(null);
const detailOpen = ref(false);
function openDelivery(d: WebhookDelivery) {
    detail.value = d;
    detailOpen.value = true;
}

const payloadExample = `{
  "type": "INSERT",
  "table": "orders",
  "record": { "id": 42, "total": 1999, "status": "paid" },
  "old_record": null,
  "project": "abcdefghijklmnopqrst",
  "commit_timestamp": "2026-12-21T10:15:03.120Z"
}`;
</script>

<template>
    <ProjectLayout title="Webhooks">
        <PageHeader
            title="Webhooks"
            description="Send committed row changes to your own endpoints. Each delivery is signed, retried with backoff and logged below."
        >
            <Button @click="openNew"><Plus /> New webhook</Button>
        </PageHeader>

        <EmptyState
            v-if="!webhooks.length"
            :icon="WebhookIcon"
            title="No webhooks yet"
            description="Point a webhook at a URL and Tidepool POSTs every insert, update or delete on the tables you choose."
        >
            <Button @click="openNew"><Plus /> New webhook</Button>
        </EmptyState>

        <div v-else class="overflow-hidden rounded-lg border bg-card">
            <table class="w-full text-sm">
                <thead class="border-b bg-surface text-xs text-muted-foreground">
                    <tr>
                        <th class="px-4 py-2 text-left font-medium">Webhook</th>
                        <th class="hidden px-3 py-2 text-left font-medium md:table-cell">Table</th>
                        <th class="hidden px-3 py-2 text-left font-medium sm:table-cell">Events</th>
                        <th class="px-3 py-2 text-left font-medium">Enabled</th>
                        <th class="w-28 px-4 py-2" />
                    </tr>
                </thead>
                <tbody>
                    <tr v-for="w in webhooks" :key="w.id" class="border-b last:border-0">
                        <td class="max-w-0 px-4 py-2.5">
                            <button type="button" class="block max-w-full text-left" @click="openEdit(w)">
                                <span class="block truncate font-medium hover:text-brand-text">{{ w.name || w.url }}</span>
                                <span v-if="w.name && w.name !== w.url" class="block truncate font-mono text-xs text-muted-foreground">{{ w.url }}</span>
                            </button>
                        </td>
                        <td class="hidden px-3 py-2.5 font-mono text-xs md:table-cell">{{ w.table === '*' ? 'all tables' : w.table }}</td>
                        <td class="hidden px-3 py-2.5 sm:table-cell">
                            <div class="flex flex-wrap gap-1">
                                <span
                                    v-for="e in w.events ?? []"
                                    :key="e"
                                    class="rounded border bg-secondary px-1 font-mono text-[10px] text-muted-foreground"
                                    >{{ e }}</span
                                >
                            </div>
                        </td>
                        <td class="px-3 py-2.5">
                            <Switch
                                :model-value="w.enabled"
                                :disabled="toggling === w.id"
                                :aria-label="`${w.enabled ? 'Disable' : 'Enable'} ${w.name || w.url}`"
                                @update:model-value="setEnabled(w, $event)"
                            />
                        </td>
                        <td class="px-4 py-2.5">
                            <div class="flex items-center justify-end gap-1">
                                <Button variant="outline" size="sm" :disabled="testing === w.id" @click="sendTest(w)">
                                    <Loader2 v-if="testing === w.id" class="animate-spin" />
                                    <Send v-else />
                                    Test
                                </Button>
                                <DropdownMenu>
                                    <DropdownMenuTrigger as-child>
                                        <Button variant="ghost" size="icon-sm" :aria-label="`Actions for ${w.name || w.url}`">
                                            <MoreHorizontal />
                                        </Button>
                                    </DropdownMenuTrigger>
                                    <DropdownMenuContent align="end">
                                        <DropdownMenuItem @select="openEdit(w)"><Pencil /> Edit</DropdownMenuItem>
                                        <DropdownMenuItem @select="filter = String(w.id)"><RefreshCw /> Show deliveries</DropdownMenuItem>
                                        <DropdownMenuSeparator />
                                        <DropdownMenuItem class="text-destructive focus:text-destructive" @select="remove(w)">
                                            <Trash2 /> Delete
                                        </DropdownMenuItem>
                                    </DropdownMenuContent>
                                </DropdownMenu>
                            </div>
                        </td>
                    </tr>
                </tbody>
            </table>
        </div>

        <!-- Deliveries -->
        <section v-if="webhooks.length" class="flex flex-col gap-3" aria-labelledby="deliveries-title">
            <div class="flex flex-wrap items-center gap-3">
                <h2 id="deliveries-title" class="text-sm font-medium">Recent deliveries</h2>
                <span class="flex items-center gap-1.5 text-xs text-muted-foreground">
                    <span class="size-1.5 animate-pulse rounded-full bg-brand" aria-hidden="true" /> Live
                </span>
                <div class="ml-auto flex items-center gap-2">
                    <Select v-model="filter">
                        <SelectTrigger size="sm" class="w-56" aria-label="Filter deliveries by webhook"><SelectValue /></SelectTrigger>
                        <SelectContent>
                            <SelectItem value="all">All webhooks</SelectItem>
                            <SelectItem v-for="w in webhooks" :key="w.id" :value="String(w.id)">{{ w.name || w.url }}</SelectItem>
                        </SelectContent>
                    </Select>
                    <Button variant="ghost" size="icon-sm" aria-label="Refresh deliveries" @click="refreshDeliveries"><RefreshCw /></Button>
                </div>
            </div>

            <div v-if="loadingDeliveries" class="flex items-center justify-center gap-2 rounded-lg border p-8 text-xs text-muted-foreground">
                <Loader2 class="size-4 animate-spin" /> Loading deliveries…
            </div>
            <EmptyState
                v-else-if="!deliveries.length"
                compact
                :icon="Send"
                title="No deliveries yet"
                description="Change a row in a watched table, or press Test to send a sample event."
            />
            <div v-else class="overflow-hidden rounded-lg border bg-card">
                <table class="w-full text-sm">
                    <thead class="border-b bg-surface text-xs text-muted-foreground">
                        <tr>
                            <th class="px-4 py-2 text-left font-medium">Status</th>
                            <th class="px-3 py-2 text-left font-medium">Event</th>
                            <th class="hidden px-3 py-2 text-left font-medium md:table-cell">Webhook</th>
                            <th class="hidden px-3 py-2 text-left font-medium lg:table-cell">Error</th>
                            <th class="px-3 py-2 text-right font-medium">Attempt</th>
                            <th class="hidden px-3 py-2 text-right font-medium sm:table-cell">Duration</th>
                            <th class="px-4 py-2 text-right font-medium">When</th>
                        </tr>
                    </thead>
                    <tbody>
                        <tr
                            v-for="d in deliveries"
                            :key="d.id"
                            tabindex="0"
                            class="cursor-pointer border-b last:border-0 hover:bg-accent/40 focus-visible:bg-accent/40 focus-visible:outline-none"
                            @click="openDelivery(d)"
                            @keydown.enter="openDelivery(d)"
                        >
                            <td class="px-4 py-2"><StatusBadge :code="d.status_code" /></td>
                            <td class="px-3 py-2 font-mono text-xs">{{ d.event }}</td>
                            <td class="hidden max-w-48 truncate px-3 py-2 text-xs text-muted-foreground md:table-cell">
                                {{ byId.get(d.webhook_id)?.name || byId.get(d.webhook_id)?.url || `#${d.webhook_id}` }}
                            </td>
                            <td class="hidden max-w-64 truncate px-3 py-2 text-xs text-destructive lg:table-cell">{{ d.error ?? '' }}</td>
                            <td class="px-3 py-2 text-right text-xs text-muted-foreground tabular-nums">{{ d.attempt }}</td>
                            <td class="hidden px-3 py-2 text-right text-xs text-muted-foreground tabular-nums sm:table-cell">
                                {{ formatDuration(d.duration_ms) }}
                            </td>
                            <td class="px-4 py-2 text-right text-xs text-muted-foreground">{{ timeAgo(d.created_at) }}</td>
                        </tr>
                    </tbody>
                </table>
            </div>
        </section>

        <!-- How it works -->
        <section class="grid gap-4 rounded-lg border bg-card p-5 lg:grid-cols-2" aria-labelledby="wh-how">
            <div class="flex flex-col gap-3 text-sm">
                <h2 id="wh-how" class="font-medium">What your endpoint receives</h2>
                <p class="text-muted-foreground">
                    A <code class="font-mono text-xs">POST</code> with a JSON body for every committed change. Answer with
                    any 2xx status within 10 seconds; anything else is retried with backoff, up to 3 attempts.
                </p>
                <ul class="flex flex-col gap-1.5 text-xs text-muted-foreground">
                    <li><code class="font-mono text-foreground">X-Tidepool-Signature</code>: <code class="font-mono">sha256=</code> plus the hex HMAC-SHA256 of the raw body, keyed with the webhook secret</li>
                    <li><code class="font-mono text-foreground">X-Tidepool-Event</code>: INSERT, UPDATE, DELETE, or TEST for test sends</li>
                    <li><code class="font-mono text-foreground">X-Tidepool-Delivery</code>: a unique id, the same across retries</li>
                </ul>
                <p class="text-xs text-muted-foreground">
                    The signing secret is shown once, when you create the webhook. Open any delivery for a Node
                    verification snippet.
                </p>
            </div>
            <CodeBlock :code="payloadExample" language="json" title="payload" />
        </section>

        <WebhookSheet v-model:open="sheetOpen" :webhook="editing" :tables="tables" @saved="onSaved" />
        <DeliverySheet v-model:open="detailOpen" :delivery="detail" :webhook="detail ? byId.get(detail.webhook_id) : null" />
    </ProjectLayout>
</template>
