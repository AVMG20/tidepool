<script setup lang="ts">
import { router, usePage } from '@inertiajs/vue3';
import {
    Check,
    ChevronRight,
    Folder,
    FolderOpen,
    FolderPlus,
    Globe,
    LayoutGrid,
    List,
    Loader2,
    Lock,
    MoreHorizontal,
    Plus,
    RefreshCw,
    Search,
    Trash2,
    TriangleAlert,
    Upload,
    X,
} from '@lucide/vue';
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { toast } from 'vue-sonner';
import EmptyState from '@/components/EmptyState.vue';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuLabel,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Input } from '@/components/ui/input';
import { Skeleton } from '@/components/ui/skeleton';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import NewBucketDialog from '@/components/storage/NewBucketDialog.vue';
import ObjectSheet from '@/components/storage/ObjectSheet.vue';
import ObjectThumb from '@/components/storage/ObjectThumb.vue';
import {
    entriesAt,
    isRenderable,
    objectUrl,
    type BucketRecord,
    type Entry,
    type FileEntry,
    type StoredObject,
} from '@/components/storage/storage';
import { useApi } from '@/composables/useApi';
import { confirm } from '@/composables/useConfirm';
import { useTidepool } from '@/composables/useTidepool';
import ProjectLayout from '@/layouts/ProjectLayout.vue';
import { formatBytes, pluralize, timeAgo } from '@/lib/format';
import { cn } from '@/lib/utils';
import type { ProjectProps } from '@/types';

const props = defineProps<{
    buckets: BucketRecord[] | null;
    bucket: BucketRecord | null;
}>();

const page = usePage<ProjectProps>();
const project = computed(() => page.props.project);
const api = useApi();
const tp = useTidepool();
const origin = window.location.origin;

const buckets = computed(() => props.buckets ?? []);
const bucketSearch = ref('');
const filteredBuckets = computed(() =>
    buckets.value.filter((b) => b.name.toLowerCase().includes(bucketSearch.value.trim().toLowerCase())),
);
const newBucketOpen = ref(false);

// ---- Listing ----------------------------------------------------------------

const objects = ref<StoredObject[]>([]);
const loading = ref(false);
const listError = ref<string | null>(null);
const prefix = ref('');
/** Folders created in this session that have no files yet. */
const virtualFolders = ref<string[]>([]);
const search = ref('');

function readView(): 'grid' | 'list' {
    try {
        return localStorage.getItem('tidepool.storage.view') === 'list' ? 'list' : 'grid';
    } catch {
        return 'grid';
    }
}
const view = ref<'grid' | 'list'>(readView());
watch(view, (v) => {
    try {
        localStorage.setItem('tidepool.storage.view', v);
    } catch {
        // ignore
    }
});

async function load() {
    if (!props.bucket) return;
    loading.value = true;
    listError.value = null;
    const res = await tp.storage.from(props.bucket.name).list();
    loading.value = false;
    if (res.error) {
        listError.value = res.error.message;
        return;
    }
    objects.value = res.data as unknown as StoredObject[];
}

const selected = ref(new Set<string>());

watch(
    () => props.bucket?.name,
    () => {
        prefix.value = '';
        objects.value = [];
        selected.value = new Set();
        virtualFolders.value = [];
        search.value = '';
        void load();
    },
    { immediate: true },
);

const entries = computed<Entry[]>(() => {
    const list = entriesAt(objects.value, prefix.value);
    const names = new Set(list.filter((e) => e.kind === 'folder').map((e) => e.name));
    for (const f of virtualFolders.value) {
        if (!f.startsWith(prefix.value)) continue;
        const rest = f.slice(prefix.value.length).replace(/\/$/, '');
        if (rest && !rest.includes('/') && !names.has(rest)) {
            list.unshift({ kind: 'folder', name: rest, prefix: f, count: 0, size: 0 });
            names.add(rest);
        }
    }
    const q = search.value.trim().toLowerCase();
    return q ? list.filter((e) => e.name.toLowerCase().includes(q)) : list;
});
const files = computed(() => entries.value.filter((e): e is FileEntry => e.kind === 'file'));
const totalSize = computed(() => objects.value.reduce((n, o) => n + o.size, 0));

const crumbs = computed(() => {
    const parts = prefix.value.split('/').filter(Boolean);
    return parts.map((name, i) => ({ name, prefix: parts.slice(0, i + 1).join('/') + '/' }));
});

function openFolder(p: string) {
    prefix.value = p;
    selected.value = new Set();
    search.value = '';
}

async function newFolder() {
    const name = window.prompt('Folder name')?.trim().replace(/^\/+|\/+$/g, '');
    if (!name) return;
    if (!/^[^\\?#%]+$/.test(name)) {
        toast.error('Folder names cannot contain \\ ? # or %');
        return;
    }
    const p = `${prefix.value}${name}/`;
    virtualFolders.value.push(p);
    openFolder(p);
    toast.info('Upload a file to keep this folder', { description: 'Folders exist as long as they hold files.' });
}

// ---- Thumbnails ---------------------------------------------------------------

function thumbUrl(o: StoredObject): string | null {
    if (!props.bucket) return null;
    if (o.content_type === 'image/svg+xml') {
        return objectUrl(origin, project.value.ref, props.bucket.name, o.name, {
            apikey: props.bucket.public ? undefined : page.props.token,
            version: o.etag,
        });
    }
    if (!isRenderable(o)) return null;
    return objectUrl(origin, project.value.ref, props.bucket.name, o.name, {
        transform: { width: 320, height: 320, fit: 'cover', format: 'webp', quality: 70 },
        apikey: props.bucket.public ? undefined : page.props.token,
        version: o.etag,
    });
}

// ---- Selection and deletion -------------------------------------------------------

const allSelected = computed(() => files.value.length > 0 && files.value.every((f) => selected.value.has(f.object.name)));

function toggle(name: string, on: boolean) {
    const s = new Set(selected.value);
    if (on) s.add(name);
    else s.delete(name);
    selected.value = s;
}

function toggleAll(on: boolean) {
    selected.value = on ? new Set(files.value.map((f) => f.object.name)) : new Set();
}

async function removeObjects(names: string[]) {
    if (!props.bucket || !names.length) return;
    const ok = await confirm({
        title: names.length === 1 ? `Delete ${names[0]!.split('/').pop()}?` : `Delete ${names.length} files?`,
        description: 'Deleted files and their image renders cannot be recovered.',
        confirmText: 'Delete',
        destructive: true,
    });
    if (!ok) return;
    const res = await tp.storage.from(props.bucket.name).remove(names);
    if (res.error) {
        toast.error('Could not delete', { description: res.error.message });
    } else {
        toast.success(names.length === 1 ? 'File deleted' : `${names.length} files deleted`);
    }
    selected.value = new Set();
    if (detail.value && names.includes(detail.value.name)) detailOpen.value = false;
    await load();
}

// ---- Details sheet ------------------------------------------------------------------

const detail = ref<StoredObject | null>(null);
const detailOpen = ref(false);
function openDetail(o: StoredObject) {
    detail.value = o;
    detailOpen.value = true;
}

// ---- Uploads ------------------------------------------------------------------------

interface UploadItem {
    id: number;
    name: string;
    size: number;
    status: 'uploading' | 'done' | 'error';
    error?: string;
}
const uploads = ref<UploadItem[]>([]);
const fileInput = ref<HTMLInputElement>();
let uploadSeq = 0;

async function uploadFiles(list: FileList | File[]) {
    if (!props.bucket) return;
    const filesToSend = Array.from(list);
    if (!filesToSend.length) return;
    const bucket = props.bucket.name;
    const items = filesToSend.map<UploadItem>((f) => ({
        id: ++uploadSeq,
        name: f.name,
        size: f.size,
        status: 'uploading',
    }));
    uploads.value = [...items, ...uploads.value].slice(0, 30);

    let ok = 0;
    // A few at a time keeps big batches from saturating the connection.
    const queue = filesToSend.map((f, i) => ({ f, item: items[i]! }));
    async function worker() {
        for (let next = queue.shift(); next; next = queue.shift()) {
            const path = prefix.value + ((next.f as File & { webkitRelativePath?: string }).webkitRelativePath || next.f.name);
            const res = await tp.storage.from(bucket).upload(path, next.f, { upsert: true, contentType: next.f.type || undefined });
            const u = uploads.value.find((x) => x.id === next.item.id);
            if (!u) continue;
            if (res.error) {
                u.status = 'error';
                u.error = res.error.message;
            } else {
                u.status = 'done';
                ok++;
            }
        }
    }
    await Promise.all(Array.from({ length: Math.min(3, queue.length) }, worker));
    const failed = items.length - ok;
    if (ok) toast.success(`Uploaded ${pluralize(ok, 'file')}`);
    if (failed) toast.error(`${pluralize(failed, 'upload')} failed`, { description: 'See the upload list for details.' });
    virtualFolders.value = virtualFolders.value.filter((f) => !prefix.value.startsWith(f));
    await load();
}

function onPick(e: Event) {
    const input = e.target as HTMLInputElement;
    if (input.files) void uploadFiles(input.files);
    input.value = '';
}

const dragging = ref(false);
let dragDepth = 0;
function onDragEnter(e: DragEvent) {
    if (!props.bucket || !e.dataTransfer?.types.includes('Files')) return;
    dragDepth++;
    dragging.value = true;
}
function onDragLeave() {
    dragDepth = Math.max(0, dragDepth - 1);
    if (!dragDepth) dragging.value = false;
}
function onDrop(e: DragEvent) {
    dragDepth = 0;
    dragging.value = false;
    if (e.dataTransfer?.files.length) void uploadFiles(e.dataTransfer.files);
}

function onPaste(e: ClipboardEvent) {
    const target = e.target as HTMLElement | null;
    if (target?.closest('input, textarea, [contenteditable]')) return;
    if (e.clipboardData?.files.length) void uploadFiles(e.clipboardData.files);
}
onMounted(() => window.addEventListener('paste', onPaste));
onBeforeUnmount(() => window.removeEventListener('paste', onPaste));

// ---- Bucket settings ----------------------------------------------------------------

async function setPublic(on: boolean) {
    if (!props.bucket) return;
    if (on) {
        const ok = await confirm({
            title: `Make ${props.bucket.name} public?`,
            description: 'Anyone with a file URL will be able to download it and its image renders without a key.',
            confirmText: 'Make public',
        });
        if (!ok) return;
    }
    const res = await api.patch<BucketRecord>(`/buckets/${encodeURIComponent(props.bucket.name)}`, { public: on });
    if (res.error) {
        toast.error('Could not update the bucket', { description: res.error.message });
        return;
    }
    toast.success(on ? 'Bucket is now public' : 'Bucket is now private');
    router.reload({ only: ['buckets', 'bucket'] });
}

async function deleteBucket() {
    const b = props.bucket;
    if (!b) return;
    const ok = await confirm({
        title: `Delete bucket ${b.name}?`,
        description: `This deletes the bucket and every file in it (${pluralize(objects.value.length, 'file')}, ${formatBytes(totalSize.value)}). This cannot be undone.`,
        confirmText: 'Delete bucket',
        destructive: true,
        typeToConfirm: b.name,
    });
    if (!ok) return;
    const res = await api.del(`/buckets/${encodeURIComponent(b.name)}`);
    if (res.error) {
        toast.error('Could not delete the bucket', { description: res.error.message });
        return;
    }
    toast.success(`Bucket ${b.name} deleted`);
    router.visit(`/project/${project.value.ref}/storage`);
}

function bucketHref(name: string) {
    return `/project/${project.value.ref}/storage/${encodeURIComponent(name)}`;
}
</script>

<template>
    <ProjectLayout title="Storage" sidebar-title="Storage" flush>
        <template #sidebar>
            <div class="flex flex-col gap-2 border-b p-3">
                <Button size="sm" variant="outline" class="w-full justify-start" @click="newBucketOpen = true">
                    <Plus /> New bucket
                </Button>
                <div v-if="buckets.length > 6" class="relative">
                    <Search class="pointer-events-none absolute top-1/2 left-2 size-3.5 -translate-y-1/2 text-muted-foreground" />
                    <Input v-model="bucketSearch" placeholder="Search buckets" class="h-7 pl-7 text-xs" aria-label="Search buckets" />
                </div>
            </div>
            <nav aria-label="Buckets" class="flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto p-2">
                <p class="px-2 pt-1 pb-1.5 label-xs">Buckets</p>
                <Link
                    v-for="b in filteredBuckets"
                    :key="b.name"
                    :href="bucketHref(b.name)"
                    :aria-current="bucket?.name === b.name ? 'page' : undefined"
                    :class="
                        cn(
                            'group flex items-center gap-2 rounded-md px-2 py-1.5 text-sm text-muted-foreground hover:bg-sidebar-accent hover:text-foreground',
                            bucket?.name === b.name && 'bg-sidebar-accent text-foreground',
                        )
                    "
                >
                    <component :is="bucket?.name === b.name ? FolderOpen : Folder" class="size-4 shrink-0" />
                    <span class="min-w-0 flex-1 truncate">{{ b.name }}</span>
                    <Globe v-if="b.public" class="size-3 shrink-0 text-brand-text" aria-label="Public" />
                    <Lock v-else class="size-3 shrink-0 text-subtle-foreground" aria-label="Private" />
                </Link>
                <p v-if="!buckets.length" class="px-2 py-3 text-xs text-muted-foreground">No buckets yet.</p>
                <p v-else-if="!filteredBuckets.length" class="px-2 py-3 text-xs text-muted-foreground">No match.</p>
            </nav>
        </template>

        <!-- No bucket selected -->
        <div v-if="!bucket" class="flex-1 overflow-y-auto">
            <div class="mx-auto flex max-w-5xl flex-col gap-6 px-4 py-8 sm:px-6 lg:px-8">
                <header class="flex flex-wrap items-end justify-between gap-4">
                    <div>
                        <h1 class="text-xl font-semibold tracking-tight">Storage</h1>
                        <p class="mt-1 max-w-2xl text-sm text-muted-foreground">
                            Store files in buckets and serve them over HTTP. Images can be resized and converted on the
                            fly with the render endpoint.
                        </p>
                    </div>
                    <Button @click="newBucketOpen = true"><Plus /> New bucket</Button>
                </header>
                <EmptyState
                    v-if="!buckets.length"
                    :icon="FolderOpen"
                    title="Create your first bucket"
                    description="Buckets hold files such as avatars, uploads or product images. Make one public to serve files without a key."
                >
                    <Button @click="newBucketOpen = true"><Plus /> New bucket</Button>
                </EmptyState>
                <div v-else class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
                    <Link
                        v-for="b in buckets"
                        :key="b.name"
                        :href="bucketHref(b.name)"
                        class="group flex flex-col gap-3 rounded-lg border bg-card p-4 transition-colors hover:border-border-strong hover:bg-accent/40"
                    >
                        <div class="flex items-center gap-2">
                            <Folder class="size-4 text-muted-foreground group-hover:text-foreground" />
                            <span class="truncate font-medium">{{ b.name }}</span>
                            <Badge :variant="b.public ? 'default' : 'secondary'" class="ml-auto">
                                {{ b.public ? 'Public' : 'Private' }}
                            </Badge>
                        </div>
                        <p class="text-xs text-muted-foreground">
                            <template v-if="b.file_size_limit">Max {{ formatBytes(b.file_size_limit) }} per file. </template>
                            <template v-if="b.allowed_mime_types?.length">Accepts {{ b.allowed_mime_types.join(', ') }}.</template>
                            <template v-if="!b.file_size_limit && !b.allowed_mime_types?.length">Any file type, no size limit.</template>
                        </p>
                    </Link>
                </div>
            </div>
        </div>

        <!-- File browser -->
        <section
            v-else
            class="relative flex min-h-0 flex-1 flex-col"
            :aria-label="`Files in ${bucket.name}`"
            @dragenter.prevent="onDragEnter"
            @dragover.prevent
            @dragleave.prevent="onDragLeave"
            @drop.prevent="onDrop"
        >
            <!-- Toolbar -->
            <div class="flex min-h-11 flex-wrap items-center gap-2 border-b px-4 py-1.5">
                <nav aria-label="Folder" class="flex min-w-0 flex-1 items-center gap-0.5 text-sm">
                    <button
                        type="button"
                        class="flex items-center gap-1.5 rounded px-1.5 py-0.5 font-medium text-foreground hover:bg-accent"
                        @click="openFolder('')"
                    >
                        <component :is="bucket.public ? Globe : Lock" class="size-3.5 text-muted-foreground" />
                        {{ bucket.name }}
                    </button>
                    <template v-for="c in crumbs" :key="c.prefix">
                        <ChevronRight class="size-3.5 shrink-0 text-subtle-foreground" />
                        <button
                            type="button"
                            class="truncate rounded px-1.5 py-0.5 text-muted-foreground hover:bg-accent hover:text-foreground"
                            @click="openFolder(c.prefix)"
                        >
                            {{ c.name }}
                        </button>
                    </template>
                </nav>
                <div class="relative hidden sm:block">
                    <Search class="pointer-events-none absolute top-1/2 left-2 size-3.5 -translate-y-1/2 text-muted-foreground" />
                    <Input v-model="search" placeholder="Filter files" class="h-7 w-44 pl-7 text-xs" aria-label="Filter files" />
                </div>
                <div class="flex items-center rounded-md border p-0.5" role="group" aria-label="View">
                    <button
                        type="button"
                        :aria-pressed="view === 'grid'"
                        aria-label="Grid view"
                        :class="cn('rounded p-1 text-muted-foreground hover:text-foreground', view === 'grid' && 'bg-accent text-foreground')"
                        @click="view = 'grid'"
                    >
                        <LayoutGrid class="size-3.5" />
                    </button>
                    <button
                        type="button"
                        :aria-pressed="view === 'list'"
                        aria-label="List view"
                        :class="cn('rounded p-1 text-muted-foreground hover:text-foreground', view === 'list' && 'bg-accent text-foreground')"
                        @click="view = 'list'"
                    >
                        <List class="size-3.5" />
                    </button>
                </div>
                <Tooltip>
                    <TooltipTrigger as-child>
                        <Button variant="ghost" size="icon-sm" aria-label="Refresh" @click="load">
                            <RefreshCw :class="loading && 'animate-spin'" />
                        </Button>
                    </TooltipTrigger>
                    <TooltipContent>Refresh</TooltipContent>
                </Tooltip>
                <Button variant="outline" size="sm" @click="newFolder"><FolderPlus /> Folder</Button>
                <Button size="sm" @click="fileInput?.click()"><Upload /> Upload</Button>
                <input ref="fileInput" type="file" multiple class="hidden" @change="onPick" />
                <DropdownMenu>
                    <DropdownMenuTrigger as-child>
                        <Button variant="ghost" size="icon-sm" aria-label="Bucket settings"><MoreHorizontal /></Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end" class="w-56">
                        <DropdownMenuLabel class="label-xs">Bucket</DropdownMenuLabel>
                        <DropdownMenuItem v-if="!bucket.public" @select="setPublic(true)"><Globe /> Make public</DropdownMenuItem>
                        <DropdownMenuItem v-else @select="setPublic(false)"><Lock /> Make private</DropdownMenuItem>
                        <DropdownMenuSeparator />
                        <DropdownMenuItem class="text-destructive focus:text-destructive" @select="deleteBucket">
                            <Trash2 /> Delete bucket
                        </DropdownMenuItem>
                    </DropdownMenuContent>
                </DropdownMenu>
            </div>

            <!-- Selection bar -->
            <div
                v-if="selected.size"
                class="flex items-center gap-3 border-b bg-brand/5 px-4 py-1.5 text-xs text-foreground"
                role="status"
            >
                <span>{{ pluralize(selected.size, 'file') }} selected</span>
                <button type="button" class="text-muted-foreground hover:text-foreground" @click="selected = new Set()">
                    Clear
                </button>
                <Button variant="destructive" size="xs" class="ml-auto" @click="removeObjects([...selected])">
                    <Trash2 /> Delete
                </Button>
            </div>

            <!-- Content -->
            <div class="min-h-0 flex-1 overflow-y-auto">
                <div v-if="listError" class="p-6">
                    <EmptyState :icon="TriangleAlert" title="Could not list files" :description="listError">
                        <Button variant="outline" size="sm" @click="load"><RefreshCw /> Try again</Button>
                    </EmptyState>
                </div>

                <div v-else-if="loading && !objects.length" class="grid grid-cols-2 gap-3 p-4 sm:grid-cols-3 md:grid-cols-4 xl:grid-cols-6">
                    <div v-for="i in 12" :key="i" class="flex flex-col gap-2">
                        <Skeleton class="aspect-square w-full rounded-md" />
                        <Skeleton class="h-3 w-3/4" />
                    </div>
                </div>

                <div v-else-if="!entries.length" class="p-6">
                    <EmptyState
                        :icon="Upload"
                        :title="search ? 'No files match' : prefix ? 'This folder is empty' : 'This bucket is empty'"
                        :description="
                            search
                                ? `Nothing here is named like “${search}”.`
                                : 'Drop files anywhere on this page, paste them, or use the upload button.'
                        "
                    >
                        <Button v-if="!search" size="sm" @click="fileInput?.click()"><Upload /> Upload files</Button>
                    </EmptyState>
                </div>

                <!-- Grid -->
                <div v-else-if="view === 'grid'" class="grid grid-cols-2 gap-3 p-4 sm:grid-cols-3 md:grid-cols-4 xl:grid-cols-6">
                    <template v-for="e in entries" :key="e.kind + e.name">
                        <button
                            v-if="e.kind === 'folder'"
                            type="button"
                            class="group flex flex-col gap-2 rounded-lg border bg-card p-2 text-left transition-colors hover:border-border-strong hover:bg-accent/40"
                            @click="openFolder(e.prefix)"
                        >
                            <div class="flex aspect-square items-center justify-center rounded-md bg-surface-2">
                                <Folder class="size-8 text-muted-foreground group-hover:text-foreground" :stroke-width="1.4" />
                            </div>
                            <span class="truncate px-0.5 text-xs font-medium">{{ e.name }}</span>
                            <span class="-mt-1.5 px-0.5 text-[11px] text-muted-foreground">
                                {{ e.count ? pluralize(e.count, 'file') : 'Empty' }}
                            </span>
                        </button>
                        <div
                            v-else
                            :class="
                                cn(
                                    'group relative flex flex-col gap-2 rounded-lg border bg-card p-2 transition-colors hover:border-border-strong',
                                    selected.has(e.object.name) && 'border-brand/50 bg-brand/5',
                                )
                            "
                        >
                            <Checkbox
                                :model-value="selected.has(e.object.name)"
                                :aria-label="`Select ${e.name}`"
                                :class="
                                    cn(
                                        'absolute top-3 left-3 z-10 bg-background/90 opacity-0 transition-opacity group-hover:opacity-100 focus-visible:opacity-100',
                                        selected.size && 'opacity-100',
                                    )
                                "
                                @update:model-value="toggle(e.object.name, $event === true)"
                            />
                            <button type="button" class="flex flex-col gap-2 text-left" @click="openDetail(e.object)">
                                <ObjectThumb :object="e.object" :src="thumbUrl(e.object)" class="aspect-square w-full rounded-md" />
                                <span class="truncate px-0.5 text-xs font-medium" :title="e.name">{{ e.name }}</span>
                                <span class="-mt-1.5 px-0.5 text-[11px] text-muted-foreground">{{ formatBytes(e.object.size) }}</span>
                            </button>
                        </div>
                    </template>
                </div>

                <!-- List -->
                <table v-else class="w-full text-sm">
                    <thead class="sticky top-0 z-10 bg-surface text-xs text-muted-foreground">
                        <tr class="border-b">
                            <th class="w-10 px-4 py-2 text-left font-medium">
                                <Checkbox
                                    :model-value="allSelected ? true : selected.size ? 'indeterminate' : false"
                                    aria-label="Select all files"
                                    @update:model-value="toggleAll($event === true)"
                                />
                            </th>
                            <th class="px-2 py-2 text-left font-medium">Name</th>
                            <th class="hidden px-3 py-2 text-left font-medium md:table-cell">Type</th>
                            <th class="px-3 py-2 text-right font-medium">Size</th>
                            <th class="hidden px-4 py-2 text-right font-medium sm:table-cell">Updated</th>
                        </tr>
                    </thead>
                    <tbody>
                        <tr
                            v-for="e in entries"
                            :key="e.kind + e.name"
                            :class="
                                cn(
                                    'cursor-pointer border-b hover:bg-accent/40',
                                    e.kind === 'file' && selected.has(e.object.name) && 'bg-brand/5',
                                )
                            "
                            @click="e.kind === 'folder' ? openFolder(e.prefix) : openDetail(e.object)"
                        >
                            <td class="px-4 py-1.5" @click.stop>
                                <Checkbox
                                    v-if="e.kind === 'file'"
                                    :model-value="selected.has(e.object.name)"
                                    :aria-label="`Select ${e.name}`"
                                    @update:model-value="toggle(e.object.name, $event === true)"
                                />
                            </td>
                            <td class="px-2 py-1.5">
                                <div class="flex min-w-0 items-center gap-2.5">
                                    <div
                                        v-if="e.kind === 'folder'"
                                        class="flex size-7 shrink-0 items-center justify-center rounded bg-surface-2"
                                    >
                                        <Folder class="size-4 text-muted-foreground" />
                                    </div>
                                    <ObjectThumb
                                        v-else
                                        :object="e.object"
                                        :src="thumbUrl(e.object)"
                                        class="size-7 shrink-0 rounded"
                                        icon-class="size-4"
                                    />
                                    <span class="truncate">{{ e.name }}</span>
                                </div>
                            </td>
                            <td class="hidden px-3 py-1.5 font-mono text-xs text-muted-foreground md:table-cell">
                                {{ e.kind === 'folder' ? 'folder' : e.object.content_type }}
                            </td>
                            <td class="px-3 py-1.5 text-right text-xs text-muted-foreground tabular-nums">
                                {{ e.kind === 'folder' ? (e.count ? pluralize(e.count, 'file') : '—') : formatBytes(e.object.size) }}
                            </td>
                            <td class="hidden px-4 py-1.5 text-right text-xs text-muted-foreground sm:table-cell">
                                {{ e.kind === 'file' ? timeAgo(e.object.updated_at) : '' }}
                            </td>
                        </tr>
                    </tbody>
                </table>
            </div>

            <!-- Footer -->
            <div class="flex items-center gap-3 border-t px-4 py-1.5 text-[11px] text-muted-foreground">
                <span>{{ pluralize(objects.length, 'file') }} · {{ formatBytes(totalSize) }}</span>
                <span v-if="objects.length >= 1000" class="text-warning">Showing the first 1000 files</span>
                <span class="ml-auto hidden sm:inline">Drop or paste files to upload into this folder</span>
            </div>

            <!-- Upload progress -->
            <div
                v-if="uploads.length"
                class="absolute right-4 bottom-10 z-20 flex w-80 flex-col overflow-hidden rounded-lg border bg-popover shadow-2xl"
                role="status"
                aria-live="polite"
            >
                <div class="flex items-center justify-between border-b px-3 py-2">
                    <span class="text-xs font-medium">
                        {{
                            uploads.some((u) => u.status === 'uploading')
                                ? `Uploading ${uploads.filter((u) => u.status === 'uploading').length}…`
                                : 'Uploads'
                        }}
                    </span>
                    <button type="button" aria-label="Close uploads" class="text-muted-foreground hover:text-foreground" @click="uploads = []">
                        <X class="size-3.5" />
                    </button>
                </div>
                <ul class="max-h-56 overflow-y-auto">
                    <li v-for="u in uploads" :key="u.id" class="flex items-center gap-2 border-b px-3 py-1.5 last:border-0">
                        <Loader2 v-if="u.status === 'uploading'" class="size-3.5 shrink-0 animate-spin text-muted-foreground" />
                        <Check v-else-if="u.status === 'done'" class="size-3.5 shrink-0 text-brand-text" />
                        <TriangleAlert v-else class="size-3.5 shrink-0 text-destructive" />
                        <span class="min-w-0 flex-1">
                            <span class="block truncate text-xs">{{ u.name }}</span>
                            <span v-if="u.error" class="block truncate text-[11px] text-destructive" :title="u.error">{{ u.error }}</span>
                        </span>
                        <span class="shrink-0 text-[11px] text-muted-foreground tabular-nums">{{ formatBytes(u.size) }}</span>
                    </li>
                </ul>
            </div>

            <!-- Drop overlay -->
            <div
                v-if="dragging"
                class="pointer-events-none absolute inset-2 z-30 flex flex-col items-center justify-center gap-2 rounded-lg border-2 border-dashed border-brand/60 bg-background/85 backdrop-blur-sm"
            >
                <Upload class="size-8 text-brand-text" />
                <p class="text-sm font-medium">Drop to upload</p>
                <p class="font-mono text-xs text-muted-foreground">{{ bucket.name }}/{{ prefix }}</p>
            </div>
        </section>

        <ObjectSheet
            v-if="bucket"
            v-model:open="detailOpen"
            :object="detail"
            :bucket="bucket"
            :project-ref="project.ref"
            :api-url="project.api_url"
            :token="page.props.token"
            @delete="(o) => removeObjects([o.name])"
        />
        <NewBucketDialog v-model:open="newBucketOpen" />
    </ProjectLayout>
</template>
