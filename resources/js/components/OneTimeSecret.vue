<script setup lang="ts">
import { KeyRound } from '@lucide/vue';
import CopyField from '@/components/CopyField.vue';
import { cn } from '@/lib/utils';

const props = defineProps<{ value: string; title?: string; description?: string; class?: string }>();
</script>

<template>
    <div :class="cn('flex flex-col gap-3 rounded-lg border border-brand/30 bg-brand/5 p-4', props.class)" role="status">
        <div class="flex items-start gap-3">
            <div class="flex size-8 shrink-0 items-center justify-center rounded-md border border-brand/30 bg-brand/10 text-brand-text">
                <KeyRound class="size-4" />
            </div>
            <div class="min-w-0">
                <p class="text-sm font-medium text-foreground">{{ title ?? 'Copy your new key now' }}</p>
                <p class="text-xs text-muted-foreground">
                    {{ description ?? "This is the only time it is shown. Store it somewhere safe; you can always create another one." }}
                </p>
            </div>
        </div>
        <CopyField :value="value" label="Secret" />
    </div>
</template>
