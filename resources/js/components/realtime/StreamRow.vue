<script setup lang="ts">
import { ChevronRight } from '@lucide/vue';
import { computed, ref } from 'vue';
import JsonView from '@/components/JsonView.vue';
import { cn } from '@/lib/utils';
import { changedKeys, TYPE_TONE, type StreamEntry } from './stream';

const props = defineProps<{ entry: StreamEntry; defaultOpen?: boolean }>();
const open = ref(!!props.defaultOpen && props.entry.kind !== 'system');

const label = computed(() => {
    const e = props.entry;
    if (e.kind === 'change') return e.change.type;
    if (e.kind === 'broadcast') return 'BROADCAST';
    if (e.kind === 'presence') return 'PRESENCE';
    return e.level === 'error' ? 'ERROR' : 'INFO';
});

const summary = computed(() => {
    const e = props.entry;
    if (e.kind === 'change') {
        const rec = e.change.record ?? e.change.old_record;
        const id = rec && ('id' in rec ? rec.id : Object.values(rec)[0]);
        if (e.change.type === 'UPDATE') {
            const keys = changedKeys(e.change);
            return keys.length ? `changed ${keys.join(', ')}` : 'no column changed';
        }
        if (e.change.type === 'SCHEMA') return 'schema changed';
        if (!rec) return `${e.change.count} row${e.change.count === 1 ? '' : 's'} (raw SQL, no record)`;
        // A compact one-line preview of the payload; click the row for the full JSON.
        const json = JSON.stringify(rec);
        return `${id !== undefined ? `id ${String(id)} · ` : ''}${json.length > 160 ? json.slice(0, 160) + '…' : json}`;
    }
    if (e.kind === 'broadcast') return `${e.direction === 'out' ? 'sent' : 'received'} “${e.message.event}” on ${e.message.channel}`;
    if (e.kind === 'presence') return `${e.members.length} present on ${e.channel}`;
    return e.text;
});

const time = computed(() =>
    props.entry.at.toLocaleTimeString('en-GB', { hour12: false }) + '.' + String(props.entry.at.getMilliseconds()).padStart(3, '0'),
);

const expandable = computed(() => props.entry.kind !== 'system');
const changed = computed(() => (props.entry.kind === 'change' && props.entry.change.type === 'UPDATE' ? changedKeys(props.entry.change) : []));
</script>

<template>
    <li class="border-b last:border-0">
        <button
            type="button"
            :disabled="!expandable"
            :aria-expanded="expandable ? open : undefined"
            class="flex w-full items-center gap-3 px-3 py-1.5 text-left font-mono text-xs hover:bg-accent/40 disabled:cursor-default disabled:hover:bg-transparent"
            @click="open = !open"
        >
            <ChevronRight
                :class="cn('size-3 shrink-0 text-subtle-foreground transition-transform', open && 'rotate-90', !expandable && 'invisible')"
            />
            <span class="shrink-0 text-subtle-foreground tabular-nums">{{ time }}</span>
            <span :class="cn('inline-flex h-4 w-[74px] shrink-0 items-center justify-center rounded border text-[10px]', TYPE_TONE[label])">
                {{ label }}
            </span>
            <span v-if="entry.kind === 'change'" class="shrink-0 text-foreground">{{ entry.change.table }}</span>
            <span :class="cn('min-w-0 flex-1 truncate text-muted-foreground', entry.kind !== 'change' && 'font-sans')">{{ summary }}</span>
            <span v-if="entry.kind === 'change'" class="hidden shrink-0 text-subtle-foreground sm:inline">{{ entry.change.source }}</span>
        </button>
        <div v-if="open && expandable" class="flex flex-col gap-3 border-t bg-surface px-3 py-3 pl-9">
            <template v-if="entry.kind === 'change'">
                <div v-if="changed.length" class="flex flex-wrap items-center gap-1.5 text-xs">
                    <span class="text-muted-foreground">Changed:</span>
                    <code v-for="k in changed" :key="k" class="rounded border bg-info/10 px-1.5 py-px font-mono text-[11px] text-info">{{ k }}</code>
                </div>
                <div class="grid gap-3" :class="entry.change.record && entry.change.old_record ? 'lg:grid-cols-2' : ''">
                    <div v-if="entry.change.old_record" class="flex flex-col gap-1">
                        <span class="label-xs">old_record</span>
                        <JsonView :value="entry.change.old_record" max-height="20rem" />
                    </div>
                    <div v-if="entry.change.record" class="flex flex-col gap-1">
                        <span class="label-xs">record</span>
                        <JsonView :value="entry.change.record" max-height="20rem" />
                    </div>
                </div>
                <details class="text-xs">
                    <summary class="cursor-pointer text-muted-foreground hover:text-foreground">Full change message</summary>
                    <JsonView :value="entry.change" class="mt-2" max-height="24rem" />
                </details>
            </template>
            <JsonView v-else-if="entry.kind === 'broadcast'" :value="entry.message" max-height="20rem" />
            <JsonView v-else-if="entry.kind === 'presence'" :value="entry.members" max-height="20rem" />
        </div>
    </li>
</template>
