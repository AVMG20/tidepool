<script setup lang="ts">
import { computed } from 'vue';
import { Switch } from '@/components/ui/switch';
import { useFeatures } from '@/composables/useFeatures';
import { allProjectNav } from '@/lib/nav';
import type { ProjectFeature } from '@/types';

/** The project's optional dashboard sections, each with a one-click switch. */
const props = defineProps<{ features: ProjectFeature[] }>();

const { saving, setFeature } = useFeatures();
const rows = computed(() =>
    props.features.map((f) => ({ ...f, nav: allProjectNav.find((n) => n.key === f.key) })).filter((f) => f.nav),
);
</script>

<template>
    <ul class="flex flex-col divide-y">
        <li v-for="f in rows" :key="f.key" class="flex items-center gap-3 py-2.5">
            <div
                class="flex size-8 shrink-0 items-center justify-center rounded-md border bg-surface-2 text-muted-foreground"
            >
                <component :is="f.nav!.icon" class="size-4" />
            </div>
            <div class="min-w-0 flex-1">
                <p class="text-sm font-medium">{{ f.nav!.label }}</p>
                <p class="text-xs text-muted-foreground">
                    {{ f.description
                    }}<template v-if="f.in_use && !f.enabled"> · Shown while the project uses it</template>
                </p>
            </div>
            <Switch
                :model-value="f.visible"
                :disabled="saving === f.key || (f.in_use && !f.enabled)"
                :aria-label="`${f.visible ? 'Hide' : 'Show'} ${f.nav!.label}`"
                @update:model-value="(on: boolean) => setFeature(f.key, on)"
            />
        </li>
    </ul>
</template>
