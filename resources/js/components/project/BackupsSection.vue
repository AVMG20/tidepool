<script setup lang="ts">
import { DatabaseBackup, Download, Loader2, MoreHorizontal, RotateCcw, Trash2 } from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import { toast } from 'vue-sonner';
import EmptyState from '@/components/EmptyState.vue';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { useApi } from '@/composables/useApi';
import { confirm } from '@/composables/useConfirm';
import { formatBytes, formatDate, timeAgo } from '@/lib/format';
import type { Backup, BackupSettings, Project } from '@/types';

const props = defineProps<{ project: Project; backups: Backup[]; auto: BackupSettings; maxManual: number }>();

const api = useApi();
const list = ref<Backup[]>([...props.backups]);
watch(
    () => props.backups,
    (b) => (list.value = [...b]),
);
const creating = ref(false);
const busy = ref<string | null>(null);

const base = computed(() => `/project/${encodeURIComponent(props.project.ref)}`);
const kinds: Record<Backup['kind'], { label: string; variant: 'default' | 'secondary' | 'warning' }> = {
    auto: { label: 'Auto', variant: 'default' },
    manual: { label: 'Manual', variant: 'secondary' },
    pre_restore: { label: 'Before restore', variant: 'warning' },
};

async function refresh() {
    const res = await api.get<Backup[]>('/backups');
    if (res.data) list.value = res.data;
}

async function backUp() {
    creating.value = true;
    const res = await api.post<Backup>('/backups');
    creating.value = false;
    if (res.error) {
        toast.error('Could not back up the database', { description: res.error.message });
        return;
    }
    toast.success('Backup created', { description: formatBytes(res.data.size_bytes) });
    await refresh();
}

async function restore(b: Backup) {
    const ok = await confirm({
        title: `Restore the backup from ${formatDate(b.created_at)}?`,
        description:
            'Every table, row, end user and column setting is replaced with the backup, and writes made since then are lost. The current database is backed up first, so you can undo this.',
        confirmText: 'Restore backup',
        destructive: true,
        typeToConfirm: props.project.name,
    });
    if (!ok) return;
    busy.value = b.id;
    const res = await api.post<{ restored: string; safety_backup: Backup }>(`/backups/${encodeURIComponent(b.id)}/restore`);
    busy.value = null;
    if (res.error) {
        toast.error('Could not restore the backup', { description: res.error.message });
        return;
    }
    toast.success('Database restored', { description: 'The previous database was kept as a “Before restore” backup.' });
    await refresh();
}

async function remove(b: Backup) {
    const ok = await confirm({
        title: 'Delete this backup?',
        description: `The ${kinds[b.kind].label.toLowerCase()} backup from ${formatDate(b.created_at)} is removed for good. The database itself is not touched.`,
        confirmText: 'Delete backup',
        destructive: true,
    });
    if (!ok) return;
    const res = await api.del(`/backups/${encodeURIComponent(b.id)}`);
    if (res.error) {
        toast.error('Could not delete the backup', { description: res.error.message });
        return;
    }
    list.value = list.value.filter((x) => x.id !== b.id);
    toast.success('Backup deleted');
}
</script>

<template>
    <section aria-labelledby="backups-heading" class="flex flex-col gap-3">
        <div class="flex items-center justify-between gap-3">
            <h2 id="backups-heading" class="text-sm font-medium">Backups</h2>
            <span class="text-xs text-muted-foreground">
                <template v-if="auto.enabled">Daily automatic backups, kept {{ auto.retention }} {{ auto.retention === 1 ? 'day' : 'days' }}</template>
                <template v-else>Automatic backups are off for this install</template>
            </span>
        </div>

        <div class="flex flex-col gap-4 rounded-lg border bg-card p-4 sm:flex-row sm:items-center">
            <div class="flex-1">
                <p class="text-sm font-medium">Download the database</p>
                <p class="text-xs text-muted-foreground">
                    A consistent snapshot of the live database as a standard SQLite file. Open it with
                    <code class="font-mono">sqlite3</code> or any SQLite tool.
                </p>
            </div>
            <div class="flex gap-2">
                <Button variant="outline" as-child>
                    <a :href="`${base}/database/download`" download><Download /> Download</a>
                </Button>
                <Button :disabled="creating" @click="backUp">
                    <Loader2 v-if="creating" class="animate-spin" />
                    <DatabaseBackup v-else />
                    Back up now
                </Button>
            </div>
        </div>

        <EmptyState
            v-if="list.length === 0"
            compact
            :icon="DatabaseBackup"
            title="No backups yet"
            :description="`Back up before a risky change. Each project keeps its last ${maxManual} manual backups.`"
        />
        <div v-else class="overflow-x-auto rounded-lg border bg-card">
            <Table>
                <TableHeader>
                    <TableRow>
                        <TableHead>Created</TableHead>
                        <TableHead>Kind</TableHead>
                        <TableHead class="text-right">Size</TableHead>
                        <TableHead class="w-10"><span class="sr-only">Actions</span></TableHead>
                    </TableRow>
                </TableHeader>
                <TableBody>
                    <TableRow v-for="b in list" :key="b.id">
                        <TableCell>
                            <span class="text-foreground">{{ formatDate(b.created_at) }}</span>
                            <span class="ml-2 text-xs text-muted-foreground">{{ timeAgo(b.created_at) }}</span>
                        </TableCell>
                        <TableCell>
                            <Badge :variant="kinds[b.kind].variant">{{ kinds[b.kind].label }}</Badge>
                        </TableCell>
                        <TableCell class="text-right text-muted-foreground tabular-nums">{{ formatBytes(b.size_bytes) }}</TableCell>
                        <TableCell>
                            <Loader2 v-if="busy === b.id" class="mx-auto size-4 animate-spin text-muted-foreground" />
                            <DropdownMenu v-else>
                                <DropdownMenuTrigger as-child>
                                    <Button variant="ghost" size="icon-sm" :aria-label="`Actions for the backup from ${formatDate(b.created_at)}`">
                                        <MoreHorizontal />
                                    </Button>
                                </DropdownMenuTrigger>
                                <DropdownMenuContent align="end">
                                    <DropdownMenuItem as-child>
                                        <a :href="`${base}/backups/${encodeURIComponent(b.id)}/download`" download><Download /> Download</a>
                                    </DropdownMenuItem>
                                    <DropdownMenuItem @select="restore(b)"><RotateCcw /> Restore…</DropdownMenuItem>
                                    <DropdownMenuSeparator />
                                    <DropdownMenuItem class="text-destructive focus:text-destructive" @select="remove(b)">
                                        <Trash2 /> Delete
                                    </DropdownMenuItem>
                                </DropdownMenuContent>
                            </DropdownMenu>
                        </TableCell>
                    </TableRow>
                </TableBody>
            </Table>
        </div>
    </section>
</template>
