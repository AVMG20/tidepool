<script setup lang="ts">
import { usePage } from '@inertiajs/vue3';
import type { ChangeEvent, ChannelStatus, ConnectionState, PresenceMember, RealtimeChannel } from '@tidepool/js';
import { Pause, Play, Radio, Send, Square, Trash2, Users } from '@lucide/vue';
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue';
import { toast } from 'vue-sonner';
import CodeBlock from '@/components/CodeBlock.vue';
import CopyField from '@/components/CopyField.vue';
import EmptyState from '@/components/EmptyState.vue';
import Field from '@/components/Field.vue';
import StreamRow from '@/components/realtime/StreamRow.vue';
import type { NewStreamEntry, StreamEntry } from '@/components/realtime/stream';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Textarea } from '@/components/ui/textarea';
import { useTidepool } from '@/composables/useTidepool';
import ProjectLayout from '@/layouts/ProjectLayout.vue';
import { cn } from '@/lib/utils';
import type { ProjectProps } from '@/types';

const props = defineProps<{ tables?: string[] | null; realtime_url?: string }>();

const page = usePage<ProjectProps>();
const project = computed(() => page.props.project);
const tp = useTidepool();
const tables = computed(() => props.tables ?? []);
const realtimeUrl = computed(
    () => props.realtime_url || `${project.value.api_url.replace(/^http/, 'ws')}/realtime/v1/${project.value.ref}`,
);

// ---- Connection --------------------------------------------------------------------

const connection = ref<ConnectionState>(tp.realtime.state);
let offConnection: (() => void) | undefined;
onMounted(() => {
    offConnection = tp.realtime.onConnectionChange((s) => {
        connection.value = s;
        if (s === 'open' && (listening.value || joined.value)) log('info', 'Connected');
        if (s === 'closed' && (listening.value || joined.value)) log('error', 'Connection lost, reconnecting…');
    });
});

const connectionLabel = computed(
    () => ({ idle: 'Not connected', connecting: 'Connecting…', open: 'Connected', closed: 'Disconnected' })[connection.value],
);

// ---- Stream ------------------------------------------------------------------------------

const MAX = 500;
const stream = ref<StreamEntry[]>([]);
const paused = ref(false);
const buffered = ref(0);
let seq = 0;
const pending: StreamEntry[] = [];
const stats = reactive({ INSERT: 0, UPDATE: 0, DELETE: 0, other: 0 });

function push(entry: NewStreamEntry) {
    const e = { ...entry, id: ++seq, at: new Date() } as StreamEntry;
    if (e.kind === 'change') {
        const t = e.change.type;
        if (t === 'INSERT' || t === 'UPDATE' || t === 'DELETE') stats[t]++;
        else stats.other++;
    }
    if (paused.value && e.kind !== 'system') {
        pending.push(e);
        if (pending.length > MAX) pending.shift();
        buffered.value = pending.length;
        return;
    }
    stream.value = [e, ...stream.value].slice(0, MAX);
}
function log(level: 'info' | 'error', text: string) {
    push({ kind: 'system', level, text });
}

watch(paused, (p) => {
    if (!p && pending.length) {
        stream.value = [...pending.reverse(), ...stream.value].slice(0, MAX);
        pending.length = 0;
        buffered.value = 0;
    }
});

function clear() {
    stream.value = [];
    pending.length = 0;
    buffered.value = 0;
    Object.assign(stats, { INSERT: 0, UPDATE: 0, DELETE: 0, other: 0 });
}

// ---- Change subscription ---------------------------------------------------------------

const ALL_EVENTS: ChangeEvent[] = ['INSERT', 'UPDATE', 'DELETE'];
const sub = reactive({ table: '*', events: [...ALL_EVENTS] as ChangeEvent[], filter: '' });
const listening = ref(false);
const status = ref<ChannelStatus | null>(null);
let changes: RealtimeChannel | null = null;

const filterError = computed(() => {
    const f = sub.filter.trim();
    if (!f) return null;
    return /^[A-Za-z_][A-Za-z0-9_]*=(eq|neq|gt|gte|lt|lte|in)\..*$/.test(f)
        ? null
        : 'Use column=op.value with eq, neq, gt, gte, lt, lte or in, for example status=eq.published';
});

function toggleEvent(ev: ChangeEvent, on: boolean) {
    const set = new Set(sub.events);
    if (on) set.add(ev);
    else set.delete(ev);
    sub.events = ALL_EVENTS.filter((e) => set.has(e));
}

function start() {
    if (!sub.events.length) {
        toast.error('Pick at least one event');
        return;
    }
    if (filterError.value) return;
    stop(false);
    status.value = null;
    changes = tp.channel(`inspector:${Date.now()}`);
    changes
        .on(
            'change',
            { table: sub.table, event: sub.events.length === 3 ? '*' : sub.events, filter: sub.filter.trim() || undefined },
            (change) => push({ kind: 'change', change }),
        )
        .subscribe((s, err) => {
            status.value = s;
            if (s === 'SUBSCRIBED') log('info', `Listening to ${sub.table === '*' ? 'all tables' : sub.table} (${sub.events.join(', ')})`);
            if (s === 'CHANNEL_ERROR') log('error', err?.message ?? 'Subscription failed');
            if (s === 'TIMED_OUT') log('error', 'The server did not acknowledge the subscription');
        });
    listening.value = true;
}

function stop(announce = true) {
    if (changes) {
        tp.removeChannel(changes);
        changes = null;
    }
    if (listening.value && announce) log('info', 'Stopped listening');
    listening.value = false;
    status.value = null;
}

// ---- Broadcast & presence -----------------------------------------------------------------

const bc = reactive({ channel: 'room1', event: 'cursor', payload: '{\n  "x": 120,\n  "y": 48\n}' });
const payloadError = ref<string | null>(null);
const joined = ref(false);
const tracking = ref(false);
const members = ref<PresenceMember[]>([]);
const presenceName = ref(page.props.auth?.user?.name ?? 'dashboard');
let room: RealtimeChannel | null = null;

function join() {
    leave(false);
    const name = bc.channel.trim();
    if (!name) return;
    room = tp.channel(name);
    room
        .on('broadcast', { event: '*' }, (message) => push({ kind: 'broadcast', direction: 'in', message }))
        .on('presence', (list) => {
            members.value = list;
            push({ kind: 'presence', channel: name, members: list });
        })
        .subscribe((s, err) => {
            if (s === 'CHANNEL_ERROR') log('error', err?.message ?? `Could not join ${name}`);
        });
    joined.value = true;
    log('info', `Joined channel ${name}`);
    if (tracking.value) room.track({ user: presenceName.value, online_at: new Date().toISOString() });
}

function leave(announce = true) {
    if (room) {
        tp.removeChannel(room);
        room = null;
    }
    if (joined.value && announce) log('info', `Left channel ${bc.channel}`);
    joined.value = false;
    members.value = [];
}

function send() {
    payloadError.value = null;
    let payload: unknown = {};
    if (bc.payload.trim()) {
        try {
            payload = JSON.parse(bc.payload);
        } catch (e) {
            payloadError.value = e instanceof Error ? e.message : 'Invalid JSON';
            return;
        }
    }
    if (!room) join();
    room!.send({ event: bc.event.trim() || 'message', payload });
    push({ kind: 'broadcast', direction: 'out', message: { channel: bc.channel, event: bc.event, payload } });
}

watch(tracking, (on) => {
    if (on) {
        if (!room) join();
        room?.track({ user: presenceName.value, online_at: new Date().toISOString() });
    } else {
        room?.untrack();
    }
});

onBeforeUnmount(() => {
    stop(false);
    leave(false);
    offConnection?.();
});

// ---- Code ----------------------------------------------------------------------------------

const jsCode = computed(() => {
    const event = sub.events.length === 3 ? "'*'" : sub.events.length === 1 ? `'${sub.events[0]}'` : `[${sub.events.map((e) => `'${e}'`).join(', ')}]`;
    const filter = sub.filter.trim() ? `, filter: '${sub.filter.trim()}'` : '';
    return `const channel = tp
  .channel('changes')
  .on('change', { table: '${sub.table}', event: ${event}${filter} }, (change) => {
    console.log(change.type, change.record)
  })
  .subscribe((status) => console.log(status))

// Broadcast and presence on a named channel
const room = tp
  .channel('${bc.channel}')
  .on('broadcast', { event: '${bc.event}' }, (msg) => console.log(msg.payload))
  .on('presence', (members) => console.log(members))
  .subscribe()

room.send({ event: '${bc.event}', payload: { x: 120, y: 48 } })
room.track({ user: 'alice' })

// Later
tp.removeChannel(channel)`;
});

const protocol = computed(() => {
    const msg: Record<string, unknown> = { type: 'subscribe', id: 's1', table: sub.table, events: sub.events };
    if (sub.filter.trim()) msg.filter = sub.filter.trim();
    return `// ${realtimeUrl.value}?apikey=<key or user JWT>
${JSON.stringify(msg)}
${JSON.stringify({ type: 'join', channel: bc.channel, presence: { user: 'alice' } })}
${JSON.stringify({ type: 'broadcast', channel: bc.channel, event: bc.event, payload: { x: 120, y: 48 } })}
${JSON.stringify({ type: 'ping' })}

// Server → client
{"type":"ack","id":"s1"}
{"type":"change","id":"s1","change":{"table":"${sub.table === '*' ? 'todos' : sub.table}","type":"INSERT","record":{…},"old_record":null,…}}
{"type":"presence","channel":"${bc.channel}","members":[{"id":"…","presence":{"user":"alice"}}]}`;
});
</script>

<template>
    <ProjectLayout title="Realtime" flush>
        <div class="grid min-h-0 flex-1 lg:grid-cols-[380px_minmax(0,1fr)]">
            <!-- Controls -->
            <aside class="flex min-h-0 flex-col gap-0 overflow-y-auto border-b lg:border-r lg:border-b-0">
                <div class="flex flex-col gap-1 border-b px-5 py-4">
                    <h1 class="text-base font-semibold tracking-tight">Realtime inspector</h1>
                    <p class="text-xs text-muted-foreground">
                        Watch committed row changes as they happen, and test broadcast and presence on named channels.
                    </p>
                    <div class="mt-2 flex items-center gap-2 text-xs">
                        <span
                            :class="
                                cn(
                                    'size-2 rounded-full',
                                    connection === 'open' && 'bg-brand shadow-[0_0_0_3px] shadow-brand/20',
                                    connection === 'connecting' && 'animate-pulse bg-warning',
                                    connection === 'closed' && 'bg-destructive',
                                    connection === 'idle' && 'bg-subtle-foreground',
                                )
                            "
                            aria-hidden="true"
                        />
                        <span class="text-muted-foreground" role="status">{{ connectionLabel }}</span>
                    </div>
                </div>

                <!-- Changes -->
                <section class="flex flex-col gap-4 border-b px-5 py-4" aria-labelledby="rt-changes">
                    <div class="flex items-center justify-between">
                        <h2 id="rt-changes" class="text-sm font-medium">Database changes</h2>
                        <Badge v-if="listening && status === 'SUBSCRIBED'" variant="default">Live</Badge>
                        <Badge v-else-if="listening" variant="secondary">Starting…</Badge>
                    </div>
                    <Field label="Table">
                        <Select v-model="sub.table" :disabled="listening">
                            <SelectTrigger class="w-full font-mono" aria-label="Table"><SelectValue /></SelectTrigger>
                            <SelectContent>
                                <SelectItem value="*" class="font-mono">* (all tables)</SelectItem>
                                <SelectItem v-for="t in tables" :key="t" :value="t" class="font-mono">{{ t }}</SelectItem>
                            </SelectContent>
                        </Select>
                    </Field>
                    <fieldset class="flex flex-col gap-1.5">
                        <legend class="mb-1.5 text-xs font-medium text-muted-foreground">Events</legend>
                        <div class="flex flex-wrap gap-4">
                            <label v-for="ev in ALL_EVENTS" :key="ev" class="flex items-center gap-2 font-mono text-xs">
                                <Checkbox
                                    :model-value="sub.events.includes(ev)"
                                    :disabled="listening"
                                    @update:model-value="toggleEvent(ev, $event === true)"
                                />
                                {{ ev }}
                            </label>
                        </div>
                    </fieldset>
                    <Field
                        label="Filter"
                        for="rt-filter"
                        optional
                        :error="filterError"
                        hint="Matches the new or the old record, e.g. status=eq.published or id=in.(1,2,3)"
                    >
                        <Input id="rt-filter" v-model="sub.filter" :disabled="listening" placeholder="column=eq.value" class="font-mono text-xs" />
                    </Field>
                    <Button v-if="!listening" class="w-full" @click="start"><Play /> Start listening</Button>
                    <Button v-else variant="outline" class="w-full" @click="stop()"><Square /> Stop listening</Button>
                </section>

                <!-- Broadcast -->
                <section class="flex flex-col gap-4 border-b px-5 py-4" aria-labelledby="rt-broadcast">
                    <div class="flex items-center justify-between">
                        <h2 id="rt-broadcast" class="text-sm font-medium">Broadcast & presence</h2>
                        <Badge v-if="joined" variant="default">Joined</Badge>
                    </div>
                    <div class="grid grid-cols-2 gap-3">
                        <Field label="Channel" for="bc-channel">
                            <Input id="bc-channel" v-model="bc.channel" :disabled="joined" class="font-mono text-xs" />
                        </Field>
                        <Field label="Event" for="bc-event">
                            <Input id="bc-event" v-model="bc.event" class="font-mono text-xs" />
                        </Field>
                    </div>
                    <Field label="Payload (JSON)" for="bc-payload" :error="payloadError">
                        <Textarea id="bc-payload" v-model="bc.payload" rows="4" class="font-mono text-xs" spellcheck="false" />
                    </Field>
                    <div class="flex gap-2">
                        <Button v-if="!joined" variant="outline" class="flex-1" @click="join"><Radio /> Join</Button>
                        <Button v-else variant="outline" class="flex-1" @click="leave()">Leave</Button>
                        <Button class="flex-1" @click="send"><Send /> Send</Button>
                    </div>
                    <p class="text-xs text-muted-foreground">
                        The sender doesn't receive its own broadcast. Open this page in a second tab, join the same
                        channel, and watch messages arrive.
                    </p>
                    <div class="flex flex-col gap-3 rounded-md border bg-surface-2 p-3">
                        <label for="rt-track" class="flex items-center justify-between gap-3">
                            <span class="flex flex-col">
                                <span class="text-xs font-medium">Track my presence</span>
                                <span class="text-[11px] text-muted-foreground">Share a presence state on this channel</span>
                            </span>
                            <Switch id="rt-track" v-model="tracking" />
                        </label>
                        <Input v-model="presenceName" :disabled="tracking" aria-label="Presence name" class="h-7 text-xs" placeholder="Name" />
                        <div class="flex flex-col gap-1.5">
                            <span class="flex items-center gap-1.5 text-[11px] text-muted-foreground">
                                <Users class="size-3" /> {{ members.length }} present
                            </span>
                            <ul v-if="members.length" class="flex flex-col gap-1">
                                <li
                                    v-for="(m, i) in members"
                                    :key="String(m.id ?? i)"
                                    class="flex items-center gap-2 truncate font-mono text-[11px]"
                                >
                                    <span class="size-1.5 shrink-0 rounded-full bg-brand" />
                                    <span class="truncate">{{ JSON.stringify(m.presence ?? m) }}</span>
                                </li>
                            </ul>
                        </div>
                    </div>
                </section>

                <!-- Code -->
                <section class="flex flex-col gap-3 px-5 py-4" aria-labelledby="rt-code">
                    <h2 id="rt-code" class="text-sm font-medium">Use it in your app</h2>
                    <Tabs default-value="js">
                        <TabsList>
                            <TabsTrigger value="js">JS client</TabsTrigger>
                            <TabsTrigger value="ws">WebSocket protocol</TabsTrigger>
                        </TabsList>
                        <TabsContent value="js" class="mt-3">
                            <CodeBlock :code="jsCode" language="typescript" title="realtime.ts" />
                        </TabsContent>
                        <TabsContent value="ws" class="mt-3 flex flex-col gap-3">
                            <CopyField label="WebSocket URL" :value="realtimeUrl" />
                            <CodeBlock :code="protocol" language="json" title="messages" wrap />
                        </TabsContent>
                    </Tabs>
                </section>
            </aside>

            <!-- Stream -->
            <section class="flex min-h-[28rem] flex-col lg:min-h-0" aria-label="Event stream">
                <div class="flex flex-wrap items-center gap-3 border-b px-4 py-2">
                    <h2 class="text-sm font-medium">Stream</h2>
                    <div class="flex items-center gap-2 font-mono text-[11px] text-muted-foreground">
                        <span><span class="text-brand-text">{{ stats.INSERT }}</span> insert</span>
                        <span><span class="text-info">{{ stats.UPDATE }}</span> update</span>
                        <span><span class="text-destructive">{{ stats.DELETE }}</span> delete</span>
                    </div>
                    <div class="ml-auto flex items-center gap-1.5">
                        <span v-if="buffered" class="text-xs text-warning">{{ buffered }} buffered</span>
                        <Button variant="outline" size="sm" :aria-pressed="paused" @click="paused = !paused">
                            <component :is="paused ? Play : Pause" /> {{ paused ? 'Resume' : 'Pause' }}
                        </Button>
                        <Button variant="ghost" size="sm" :disabled="!stream.length && !buffered" @click="clear">
                            <Trash2 /> Clear
                        </Button>
                    </div>
                </div>
                <div class="min-h-0 flex-1 overflow-y-auto" aria-live="off">
                    <ul v-if="stream.length">
                        <StreamRow v-for="(e, i) in stream" :key="e.id" :entry="e" :default-open="i === 0 && stats.INSERT + stats.UPDATE + stats.DELETE <= 1" />
                    </ul>
                    <div v-else class="p-6">
                        <EmptyState
                            :icon="Radio"
                            :title="listening ? 'Waiting for changes…' : 'Nothing to show yet'"
                            :description="
                                listening
                                    ? 'Insert, update or delete a row (Table editor, SQL editor, REST or an agent) and it shows up here.'
                                    : 'Start listening to a table, or join a channel and send a broadcast.'
                            "
                        >
                            <Button v-if="!listening" size="sm" @click="start"><Play /> Start listening</Button>
                            <Button v-else variant="outline" size="sm" as-child>
                                <Link :href="`/project/${project.ref}/editor`">Open the table editor</Link>
                            </Button>
                        </EmptyState>
                    </div>
                </div>
                <div class="border-t px-4 py-1.5 text-[11px] text-muted-foreground">
                    Newest first · keeps the last {{ MAX }} events · click a row to inspect it
                </div>
            </section>
        </div>
    </ProjectLayout>
</template>
