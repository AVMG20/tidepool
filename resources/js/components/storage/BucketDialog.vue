<script setup lang="ts">
import { router, usePage } from '@inertiajs/vue3';
import { ChevronRight, Loader2 } from '@lucide/vue';
import { computed, reactive, ref, watch } from 'vue';
import { toast } from 'vue-sonner';
import Field from '@/components/Field.vue';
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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { useApi } from '@/composables/useApi';
import { confirm } from '@/composables/useConfirm';
import type { ProjectProps } from '@/types';
import {
    LIMIT_DEFAULTS,
    READ_ACCESS,
    WRITE_ACCESS,
    readAccessOf,
    type BucketLimits,
    type BucketRecord,
    type ReadAccess,
    type WriteAccess,
} from './storage';

/** Creates a bucket, or with `bucket` changes its access rules and limits. */
const props = defineProps<{ bucket?: BucketRecord | null }>();
const open = defineModel<boolean>('open', { default: false });
const page = usePage<ProjectProps>();
const api = useApi();

type LimitKey = keyof BucketLimits;
const MB = 1024 * 1024;
const limitFields: { key: LimitKey; label: string; unit: 'MB' | 'count'; placeholder: string }[] = [
    {
        key: 'file_size_limit',
        label: 'Max file size (MB)',
        unit: 'MB',
        placeholder: String(LIMIT_DEFAULTS.file_size_limit / MB),
    },
    {
        key: 'user_uploads_per_minute',
        label: 'Uploads per user / min',
        unit: 'count',
        placeholder: `${LIMIT_DEFAULTS.user_uploads_per_minute}`,
    },
    {
        key: 'bucket_uploads_per_minute',
        label: 'Uploads per bucket / min',
        unit: 'count',
        placeholder: LIMIT_DEFAULTS.bucket_uploads_per_minute.toLocaleString(),
    },
    {
        key: 'max_objects_per_user',
        label: 'Files per user',
        unit: 'count',
        placeholder: LIMIT_DEFAULTS.max_objects_per_user.toLocaleString(),
    },
    { key: 'max_bytes_per_user', label: 'Storage per user (MB)', unit: 'MB', placeholder: 'No limit' },
];

const editing = computed(() => !!props.bucket);
const name = ref('');
const read = ref<ReadAccess>('owner');
const write = ref<WriteAccess>('owner');
const mimeTypes = ref('');
const limits = reactive<Record<LimitKey, string | number>>({
    file_size_limit: '',
    user_uploads_per_minute: '',
    bucket_uploads_per_minute: '',
    max_objects_per_user: '',
    max_bytes_per_user: '',
});
// The limits as the dialog opened, so untouched ones aren't resent rounded to 0.01 MB.
const initialLimits: Partial<Record<LimitKey, string>> = {};
const limitsOpen = ref(false);
const error = ref<string | null>(null);
const busy = ref(false);

const readHint = computed(() => READ_ACCESS.find((o) => o.value === read.value)?.hint);
const writeHint = computed(() => WRITE_ACCESS.find((o) => o.value === write.value)?.hint);
const limitText = (key: LimitKey) => String(limits[key] ?? '').trim();
const customLimits = computed(() => limitFields.filter((f) => limitText(f.key) !== '').length);

watch(open, (o) => {
    if (!o) return;
    const b = props.bucket;
    name.value = b?.name ?? '';
    read.value = b ? readAccessOf(b) : 'owner';
    write.value = b?.write_access ?? 'owner';
    mimeTypes.value = b?.allowed_mime_types?.join(', ') ?? '';
    for (const f of limitFields) {
        const v = b?.[f.key];
        limits[f.key] = v === null || v === undefined ? '' : String(f.unit === 'MB' ? +(v / MB).toFixed(2) : v);
        initialLimits[f.key] = limitText(f.key);
    }
    limitsOpen.value = customLimits.value > 0;
    error.value = null;
});

function limitValue(f: (typeof limitFields)[number]): number | null | undefined {
    const raw = limitText(f.key);
    if (editing.value && raw === initialLimits[f.key]) return undefined;
    if (raw === '') return editing.value ? null : undefined;
    const n = Number(raw);
    if (!Number.isFinite(n) || n < 0) throw new Error(`${f.label} must be a number of at least 0 (0 for no limit).`);
    return Math.round(f.unit === 'MB' ? n * MB : n);
}

async function submit() {
    error.value = null;
    const n = name.value.trim();
    if (!editing.value && !/^[a-z0-9][a-z0-9_-]{0,62}$/.test(n)) {
        error.value = 'Use 1-63 lowercase letters, digits, dashes and underscores (start with a letter or digit).';
        return;
    }
    const body: Record<string, unknown> = { read_access: read.value, write_access: write.value };
    if (!editing.value) body.name = n;
    try {
        for (const f of limitFields) {
            const v = limitValue(f);
            if (v !== undefined) body[f.key] = v;
        }
    } catch (e) {
        error.value = (e as Error).message;
        limitsOpen.value = true;
        return;
    }
    const types = mimeTypes.value
        .split(',')
        .map((t) => t.trim())
        .filter(Boolean);
    if (types.length || editing.value) body.allowed_mime_types = types;

    if (editing.value && read.value === 'public' && props.bucket && readAccessOf(props.bucket) !== 'public') {
        const ok = await confirm({
            title: `Make ${props.bucket.name} public?`,
            description: 'Anyone with a file URL will be able to download it and its image renders without a key.',
            confirmText: 'Make public',
        });
        if (!ok) return;
    }

    busy.value = true;
    const res = editing.value
        ? await api.patch<BucketRecord>(`/buckets/${encodeURIComponent(props.bucket!.name)}`, body)
        : await api.post<BucketRecord>('/buckets', body);
    busy.value = false;
    if (res.error) {
        error.value = res.error.message;
        return;
    }
    open.value = false;
    if (editing.value) {
        toast.success(`Bucket ${res.data.name} updated`);
        router.reload({ only: ['buckets', 'bucket'] });
        return;
    }
    toast.success(`Bucket ${res.data.name} created`);
    router.visit(`/project/${page.props.project.ref}/storage/${encodeURIComponent(res.data.name)}`);
}
</script>

<template>
    <Dialog v-model:open="open">
        <DialogContent class="max-h-[90vh] overflow-y-auto sm:max-w-lg">
            <form novalidate class="flex flex-col gap-5" @submit.prevent="submit">
                <DialogHeader>
                    <DialogTitle>{{ editing ? `${bucket!.name} settings` : 'New bucket' }}</DialogTitle>
                    <DialogDescription>
                        Who may read and write files. Your service key and the dashboard always can; the anon key never
                        writes.
                    </DialogDescription>
                </DialogHeader>
                <Field
                    v-if="!editing"
                    label="Name"
                    for="bucket-name"
                    hint="For example avatars, uploads or product-images."
                >
                    <Input
                        id="bucket-name"
                        v-model="name"
                        autocomplete="off"
                        autofocus
                        placeholder="avatars"
                        class="font-mono"
                    />
                </Field>
                <div class="grid gap-4 sm:grid-cols-2">
                    <Field label="Who can read" for="bucket-read" :hint="readHint">
                        <Select v-model="read">
                            <SelectTrigger id="bucket-read" class="w-full"><SelectValue /></SelectTrigger>
                            <SelectContent>
                                <SelectItem v-for="o in READ_ACCESS" :key="o.value" :value="o.value">{{
                                    o.label
                                }}</SelectItem>
                            </SelectContent>
                        </Select>
                    </Field>
                    <Field label="Who can upload and delete" for="bucket-write" :hint="writeHint">
                        <Select v-model="write">
                            <SelectTrigger id="bucket-write" class="w-full"><SelectValue /></SelectTrigger>
                            <SelectContent>
                                <SelectItem v-for="o in WRITE_ACCESS" :key="o.value" :value="o.value">{{
                                    o.label
                                }}</SelectItem>
                            </SelectContent>
                        </Select>
                    </Field>
                </div>
                <Field label="Allowed types" for="bucket-types" optional hint="Leave empty to accept any file type.">
                    <Input id="bucket-types" v-model="mimeTypes" placeholder="image/*, application/pdf" />
                </Field>
                <details
                    :open="limitsOpen"
                    class="group rounded-md border bg-surface-2"
                    @toggle="limitsOpen = ($event.target as HTMLDetailsElement).open"
                >
                    <summary
                        class="flex cursor-pointer list-none items-center gap-1.5 px-3 py-2 text-xs font-medium text-muted-foreground hover:text-foreground [&::-webkit-details-marker]:hidden"
                    >
                        <ChevronRight class="size-3.5 transition-transform group-open:rotate-90" />
                        Limits
                        <span class="font-normal text-subtle-foreground">
                            {{ customLimits ? `${customLimits} customized` : 'defaults' }}
                        </span>
                    </summary>
                    <div class="flex flex-col gap-3 border-t px-3 pt-3 pb-3">
                        <p class="text-xs text-muted-foreground">
                            Leave a field empty for the default shown; 0 removes the limit. The file size applies to
                            every upload, the rest only to signed-in users.
                        </p>
                        <div class="grid gap-3 sm:grid-cols-2">
                            <Field v-for="f in limitFields" :key="f.key" :label="f.label" :for="`bucket-${f.key}`">
                                <Input
                                    :id="`bucket-${f.key}`"
                                    v-model="limits[f.key]"
                                    type="number"
                                    min="0"
                                    :step="f.unit === 'MB' ? 'any' : '1'"
                                    :placeholder="f.placeholder"
                                />
                            </Field>
                        </div>
                    </div>
                </details>
                <p v-if="error" class="text-xs text-destructive" role="alert">{{ error }}</p>
                <DialogFooter>
                    <Button type="button" variant="outline" @click="open = false">Cancel</Button>
                    <Button type="submit" :disabled="busy">
                        <Loader2 v-if="busy" class="animate-spin" /> {{ editing ? 'Save' : 'Create bucket' }}
                    </Button>
                </DialogFooter>
            </form>
        </DialogContent>
    </Dialog>
</template>
