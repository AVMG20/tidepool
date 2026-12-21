<script setup lang="ts">
import { Loader2 } from '@lucide/vue';
import { computed, ref } from 'vue';
import { toast } from 'vue-sonner';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import { webJson } from '@/composables/useWebJson';
import { formatBytes, formatNumber } from '@/lib/format';
import type { BackupSettings } from '@/types';

defineProps<{ usage: { count: number; bytes: number } }>();
const settings = defineModel<BackupSettings>({ required: true });
const saving = ref(false);

const retentions = computed(() => [...new Set([1, 3, 7, 14, 30, 90, settings.value.retention])].sort((a, b) => a - b));

async function save(next: BackupSettings) {
    if (saving.value) return;
    saving.value = true;
    const res = await webJson<BackupSettings>('PUT', '/admin/backups', next);
    saving.value = false;
    if (res.error) {
        toast.error(res.error.errors.retention ?? res.error.message);
        return;
    }
    const turnedOn = res.data.enabled && !settings.value.enabled;
    settings.value = res.data;
    toast.success(
        !res.data.enabled ? 'Automatic backups are off' : turnedOn ? 'Automatic backups are on' : `Keeping ${res.data.retention} daily backups`,
    );
}
</script>

<template>
    <section class="flex flex-col gap-3 rounded-xl border bg-card p-5" aria-labelledby="backups-heading">
        <div class="flex flex-wrap items-start justify-between gap-3">
            <div>
                <h2 id="backups-heading" class="text-sm font-semibold">Automatic backups</h2>
                <p class="text-sm text-muted-foreground">
                    Back up every project's database once a day into
                    <code class="font-mono text-xs">TIDEPOOL_STORAGE_DIR/backups</code>. Manual backups from a project's settings always
                    work. Backups don't count toward users' storage quotas.
                </p>
            </div>
            <label class="flex items-center gap-2 text-sm font-medium">
                <Loader2 v-if="saving" class="size-4 animate-spin text-muted-foreground" />
                <Switch
                    :model-value="settings.enabled"
                    :disabled="saving"
                    aria-label="Automatic backups"
                    @update:model-value="(on: boolean) => save({ ...settings, enabled: on })"
                />
                {{ settings.enabled ? 'On' : 'Off' }}
            </label>
        </div>
        <div class="flex flex-wrap items-center gap-x-6 gap-y-2 text-sm">
            <div class="flex items-center gap-2">
                <span class="text-muted-foreground">Keep</span>
                <Select
                    :model-value="String(settings.retention)"
                    :disabled="saving"
                    @update:model-value="(v) => save({ ...settings, retention: Number(v) })"
                >
                    <SelectTrigger size="sm" class="w-32" aria-label="Daily backups to keep"><SelectValue /></SelectTrigger>
                    <SelectContent>
                        <SelectItem v-for="n in retentions" :key="n" :value="String(n)">{{ n }} {{ n === 1 ? 'day' : 'days' }}</SelectItem>
                    </SelectContent>
                </Select>
                <span class="text-muted-foreground">per project</span>
            </div>
            <span class="text-xs text-muted-foreground">
                {{ formatNumber(usage.count) }} {{ usage.count === 1 ? 'backup' : 'backups' }} on disk, {{ formatBytes(usage.bytes) }}
            </span>
        </div>
    </section>
</template>
