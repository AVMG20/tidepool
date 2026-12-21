<script setup lang="ts">
import { Check, Copy } from '@lucide/vue';
import { computed } from 'vue';
import { useCopy } from '@/composables/useCopy';
import { highlight } from '@/lib/highlight';
import { cn } from '@/lib/utils';

const props = withDefaults(
    defineProps<{
        code: string;
        language?: string;
        title?: string;
        class?: string;
        /** Hide the header bar and show the copy button floating. */
        bare?: boolean;
        wrap?: boolean;
    }>(),
    { language: 'plaintext' },
);

const html = computed(() => highlight(props.code, props.language));
const { copy, copied } = useCopy();
</script>

<template>
    <div
        :class="
            cn(
                'group overflow-hidden rounded-lg border bg-code',
                bare && 'flex flex-row-reverse items-start',
                props.class,
            )
        "
    >
        <div v-if="!bare" class="flex h-9 items-center justify-between border-b px-3">
            <span class="truncate font-mono text-[11px] text-muted-foreground">{{ title ?? language }}</span>
            <button
                type="button"
                class="flex items-center gap-1 rounded px-1.5 py-0.5 text-[11px] text-muted-foreground hover:bg-accent hover:text-foreground"
                @click="copy(code)"
            >
                <component :is="copied ? Check : Copy" class="size-3" />
                {{ copied ? 'Copied' : 'Copy' }}
            </button>
        </div>
        <button
            v-else
            type="button"
            aria-label="Copy code"
            class="m-2 ml-0 shrink-0 rounded border bg-surface-2 p-1.5 text-muted-foreground opacity-60 transition-opacity group-hover:opacity-100 hover:text-foreground focus-visible:opacity-100"
            @click="copy(code)"
        >
            <component :is="copied ? Check : Copy" class="size-3.5" />
        </button>
        <pre
            :class="
                cn(
                    'overflow-x-auto p-4 font-mono text-[12.5px] leading-6',
                    bare && 'min-w-0 flex-1 self-stretch pr-2',
                    wrap && 'break-all whitespace-pre-wrap',
                )
            "
        ><code class="hljs" v-html="html" /></pre>
    </div>
</template>
