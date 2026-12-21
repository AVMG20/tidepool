<script setup lang="ts">
import { computed } from 'vue';
import CodeBlock from '@/components/CodeBlock.vue';
import JsonView from '@/components/JsonView.vue';
import KeyValue from '@/components/KeyValue.vue';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { formatDate, formatDuration } from '@/lib/format';
import type { Webhook, WebhookDelivery } from '@/types';
import StatusBadge from './StatusBadge.vue';

const props = defineProps<{ delivery: WebhookDelivery | null; webhook?: Webhook | null }>();
const open = defineModel<boolean>('open', { default: false });

const headers = computed(() => {
    const d = props.delivery;
    if (!d) return '';
    const lines = [
        'POST ' + (props.webhook?.url ?? '<endpoint>'),
        'Content-Type: application/json',
        'User-Agent: Tidepool-Webhooks/1',
        `X-Tidepool-Event: ${d.event}`,
        'X-Tidepool-Delivery: <delivery id>',
        'X-Tidepool-Signature: sha256=<hex HMAC-SHA256 of the body>',
        ...Object.entries(props.webhook?.headers ?? {}).map(([k, v]) => `${k}: ${v}`),
    ];
    return lines.join('\n');
});

const verify = `import crypto from 'node:crypto'

// Use the raw request body, before JSON parsing.
export function verify(rawBody, header, secret) {
  const expected = 'sha256=' + crypto
    .createHmac('sha256', secret)
    .update(rawBody)
    .digest('hex')
  const a = Buffer.from(expected)
  const b = Buffer.from(header ?? '')
  return a.length === b.length && crypto.timingSafeEqual(a, b)
}

// Express
app.post('/hooks/tidepool', express.raw({ type: 'application/json' }), (req, res) => {
  if (!verify(req.body, req.get('X-Tidepool-Signature'), process.env.TIDEPOOL_WEBHOOK_SECRET)) {
    return res.status(401).end()
  }
  const event = JSON.parse(req.body)
  console.log(event.type, event.table, event.record)
  res.status(204).end()
})`;
</script>

<template>
    <Sheet v-model:open="open">
        <SheetContent class="w-full gap-0 p-0 sm:max-w-2xl">
            <template v-if="delivery">
                <SheetHeader class="border-b px-5 py-4">
                    <SheetTitle class="flex items-center gap-2">
                        Delivery #{{ delivery.id }} <StatusBadge :code="delivery.status_code" />
                    </SheetTitle>
                    <SheetDescription>
                        {{ delivery.event }} to {{ webhook?.name ?? `webhook ${delivery.webhook_id}` }}, attempt
                        {{ delivery.attempt }}
                    </SheetDescription>
                </SheetHeader>
                <div class="flex flex-1 flex-col gap-5 overflow-y-auto p-5">
                    <KeyValue
                        :items="[
                            { label: 'Sent', value: formatDate(delivery.created_at) },
                            { label: 'Status', value: delivery.status_code ?? 'No response' },
                            { label: 'Duration', value: formatDuration(delivery.duration_ms) },
                            { label: 'Attempt', value: delivery.attempt },
                            { label: 'Endpoint', value: webhook?.url ?? '—', mono: true },
                        ]"
                    />
                    <div v-if="delivery.error" class="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-xs text-destructive">
                        {{ delivery.error }}
                    </div>
                    <section class="flex flex-col gap-2">
                        <h3 class="label-xs">Payload</h3>
                        <JsonView :value="delivery.payload" max-height="22rem" />
                    </section>
                    <section class="flex flex-col gap-2">
                        <h3 class="label-xs">Response body</h3>
                        <JsonView v-if="delivery.response" :value="delivery.response" max-height="16rem" />
                        <p v-else class="text-xs text-muted-foreground">No response body was recorded.</p>
                    </section>
                    <section class="flex flex-col gap-2">
                        <h3 class="label-xs">Request headers</h3>
                        <CodeBlock :code="headers" language="http" bare />
                    </section>
                    <section class="flex flex-col gap-2">
                        <h3 class="label-xs">Verify the signature (Node)</h3>
                        <CodeBlock :code="verify" language="javascript" title="verify.js" />
                    </section>
                </div>
            </template>
        </SheetContent>
    </Sheet>
</template>
