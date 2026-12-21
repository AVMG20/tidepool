<script setup lang="ts">
import { Loader2, Plus, X } from '@lucide/vue';
import { computed, reactive, ref, watch } from 'vue';
import Field from '@/components/Field.vue';
import OneTimeSecret from '@/components/OneTimeSecret.vue';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { Switch } from '@/components/ui/switch';
import { useApi } from '@/composables/useApi';
import type { Webhook } from '@/types';

const EVENTS = ['INSERT', 'UPDATE', 'DELETE'] as const;

const props = defineProps<{ webhook: Webhook | null; tables: string[] }>();
const emit = defineEmits<{ saved: [webhook: Webhook] }>();
const open = defineModel<boolean>('open', { default: false });
const api = useApi();

const form = reactive({
    name: '',
    url: '',
    table: '*',
    events: [...EVENTS] as string[],
    headers: [] as { key: string; value: string }[],
    enabled: true,
});
const error = ref<string | null>(null);
const busy = ref(false);
const secret = ref<string | null>(null);
const editing = computed(() => !!props.webhook);

watch(open, (o) => {
    if (!o) return;
    secret.value = null;
    error.value = null;
    const w = props.webhook;
    form.name = w?.name ?? '';
    form.url = w?.url ?? '';
    form.table = w?.table ?? '*';
    form.events = [...(w?.events ?? EVENTS)];
    form.headers = Object.entries(w?.headers ?? {}).map(([key, value]) => ({ key, value }));
    form.enabled = w?.enabled ?? true;
});

function toggleEvent(ev: string, on: boolean) {
    const set = new Set(form.events);
    if (on) set.add(ev);
    else set.delete(ev);
    form.events = EVENTS.filter((e) => set.has(e));
}

async function submit() {
    error.value = null;
    try {
        const u = new URL(form.url);
        if (!/^https?:$/.test(u.protocol)) throw new Error();
    } catch {
        error.value = 'Enter an absolute http:// or https:// URL.';
        return;
    }
    if (!form.events.length) {
        error.value = 'Pick at least one event.';
        return;
    }
    const headers: Record<string, string> = {};
    for (const h of form.headers) if (h.key.trim()) headers[h.key.trim()] = h.value;
    const body = {
        name: form.name.trim() || form.url,
        url: form.url.trim(),
        table: form.table,
        events: form.events,
        headers,
        enabled: form.enabled,
    };
    busy.value = true;
    const res = props.webhook
        ? await api.patch<Webhook>(`/webhooks/${props.webhook.id}`, body)
        : await api.post<Webhook>('/webhooks', body);
    busy.value = false;
    if (res.error) {
        error.value = res.error.message;
        return;
    }
    emit('saved', res.data);
    if (!props.webhook && res.data.secret) {
        secret.value = res.data.secret;
        return;
    }
    open.value = false;
}
</script>

<template>
    <Sheet v-model:open="open">
        <SheetContent class="w-full gap-0 p-0 sm:max-w-lg">
            <SheetHeader class="border-b px-5 py-4">
                <SheetTitle>{{ secret ? 'Webhook created' : editing ? 'Edit webhook' : 'New webhook' }}</SheetTitle>
                <SheetDescription>
                    Tidepool POSTs each committed change as JSON to your endpoint, signed with the webhook's secret, and
                    retries failed deliveries up to 3 times.
                </SheetDescription>
            </SheetHeader>

            <div v-if="secret" class="flex flex-1 flex-col gap-4 overflow-y-auto p-5">
                <OneTimeSecret
                    :value="secret"
                    title="Copy the signing secret"
                    description="Use it to verify the X-Tidepool-Signature header. It is only shown now."
                />
                <Button class="self-end" @click="open = false">Done</Button>
            </div>

            <form novalidate v-else class="flex min-h-0 flex-1 flex-col" @submit.prevent="submit">
                <div class="flex flex-1 flex-col gap-5 overflow-y-auto p-5">
                    <Field label="Endpoint URL" for="wh-url">
                        <Input id="wh-url" v-model="form.url" type="url" required placeholder="https://example.com/hooks/tidepool" autofocus />
                    </Field>
                    <Field label="Name" for="wh-name" optional>
                        <Input id="wh-name" v-model="form.name" placeholder="Sync orders to CRM" />
                    </Field>
                    <Field label="Table">
                        <Select v-model="form.table">
                            <SelectTrigger class="w-full font-mono" aria-label="Table"><SelectValue /></SelectTrigger>
                            <SelectContent>
                                <SelectItem value="*" class="font-mono">* (all tables)</SelectItem>
                                <SelectItem v-for="t in tables" :key="t" :value="t" class="font-mono">{{ t }}</SelectItem>
                            </SelectContent>
                        </Select>
                    </Field>
                    <fieldset>
                        <legend class="mb-2 text-xs font-medium text-muted-foreground">Events</legend>
                        <div class="flex gap-5">
                            <label v-for="ev in EVENTS" :key="ev" class="flex items-center gap-2 font-mono text-xs">
                                <Checkbox :model-value="form.events.includes(ev)" @update:model-value="toggleEvent(ev, $event === true)" />
                                {{ ev }}
                            </label>
                        </div>
                    </fieldset>
                    <fieldset class="flex flex-col gap-2">
                        <legend class="mb-2 flex w-full items-center justify-between text-xs font-medium text-muted-foreground">
                            Custom headers
                        </legend>
                        <div v-for="(h, i) in form.headers" :key="i" class="flex items-center gap-2">
                            <Input v-model="h.key" placeholder="Header" class="font-mono text-xs" :aria-label="`Header ${i + 1} name`" />
                            <Input v-model="h.value" placeholder="Value" class="font-mono text-xs" :aria-label="`Header ${i + 1} value`" />
                            <Button type="button" variant="ghost" size="icon-sm" aria-label="Remove header" @click="form.headers.splice(i, 1)">
                                <X />
                            </Button>
                        </div>
                        <Button type="button" variant="outline" size="sm" class="self-start" @click="form.headers.push({ key: '', value: '' })">
                            <Plus /> Add header
                        </Button>
                        <p class="text-xs text-muted-foreground">
                            Sent with every delivery, for example an <code class="font-mono">Authorization</code> header your
                            endpoint expects.
                        </p>
                    </fieldset>
                    <label for="wh-enabled" class="flex items-center justify-between gap-4 rounded-md border bg-surface-2 p-3">
                        <span class="flex flex-col">
                            <span class="text-sm font-medium">Enabled</span>
                            <span class="text-xs text-muted-foreground">Disabled webhooks skip new changes.</span>
                        </span>
                        <Switch id="wh-enabled" v-model="form.enabled" />
                    </label>
                    <p v-if="error" class="text-xs text-destructive" role="alert">{{ error }}</p>
                </div>
                <SheetFooter class="flex-row justify-end gap-2 border-t px-5 py-3">
                    <Button type="button" variant="outline" @click="open = false">Cancel</Button>
                    <Button type="submit" :disabled="busy">
                        <Loader2 v-if="busy" class="animate-spin" /> {{ editing ? 'Save changes' : 'Create webhook' }}
                    </Button>
                </SheetFooter>
            </form>
        </SheetContent>
    </Sheet>
</template>
