<script setup lang="ts">
import { Check, Copy, Eye, EyeOff } from '@lucide/vue';
import { ref } from 'vue';
import { useCopy } from '@/composables/useCopy';
import { cn } from '@/lib/utils';

const props = defineProps<{
    value: string;
    label?: string;
    description?: string;
    /** Hide the value behind dots until revealed. */
    secret?: boolean;
    /** Show the whole value over several lines instead of a one-line input. */
    wrap?: boolean;
    class?: string;
}>();

const revealed = ref(false);
const { copy, copied } = useCopy();
const id = `copy-${Math.random().toString(36).slice(2, 9)}`;
</script>

<template>
    <div :class="cn('flex flex-col gap-1.5', props.class)">
        <label v-if="label" :for="id" class="text-xs font-medium text-muted-foreground">{{ label }}</label>
        <div
            :class="
                cn(
                    'flex items-stretch overflow-hidden rounded-md border bg-surface-2 focus-within:border-brand/60',
                    wrap ? 'min-h-8' : 'h-8',
                )
            "
        >
            <output
                v-if="wrap && !secret"
                :id="id"
                class="min-w-0 flex-1 self-center px-2.5 py-1.5 font-mono text-xs break-all text-foreground select-all"
                >{{ value }}</output
            >
            <input
                v-else
                :id="id"
                readonly
                :value="secret && !revealed ? '•'.repeat(Math.min(value.length, 40)) : value"
                class="min-w-0 flex-1 bg-transparent px-2.5 font-mono text-xs text-foreground outline-none"
                @focus="($event.target as HTMLInputElement).select()"
            />
            <button
                v-if="secret"
                type="button"
                :aria-label="revealed ? 'Hide value' : 'Reveal value'"
                class="flex items-center border-l px-2 text-muted-foreground hover:bg-accent hover:text-foreground"
                @click="revealed = !revealed"
            >
                <component :is="revealed ? EyeOff : Eye" class="size-3.5" />
            </button>
            <button
                type="button"
                :aria-label="`Copy ${label ?? 'value'}`"
                class="flex items-center gap-1 border-l px-2.5 text-xs text-muted-foreground hover:bg-accent hover:text-foreground"
                @click="copy(value, label ? `${label} copied` : 'Copied to clipboard')"
            >
                <component :is="copied ? Check : Copy" class="size-3.5" />
                <span class="hidden sm:inline">{{ copied ? 'Copied' : 'Copy' }}</span>
            </button>
        </div>
        <p v-if="description" class="text-xs text-muted-foreground">{{ description }}</p>
    </div>
</template>
