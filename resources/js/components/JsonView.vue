<script setup lang="ts">
import { computed } from 'vue';
import { highlight } from '@/lib/highlight';
import { cn } from '@/lib/utils';

const props = defineProps<{
    /** Any value; strings that hold JSON are parsed and pretty-printed. */
    value: unknown;
    class?: string;
    /** Clamp to this many lines before scrolling. */
    maxHeight?: string;
}>();

const text = computed(() => {
    let v = props.value;
    if (typeof v === 'string') {
        const t = v.trim();
        if (/^[[{]/.test(t)) {
            try {
                v = JSON.parse(t);
            } catch {
                return v as string;
            }
        } else {
            return v;
        }
    }
    if (v === undefined) return 'undefined';
    try {
        return JSON.stringify(v, null, 2);
    } catch {
        return String(v);
    }
});
const html = computed(() => highlight(text.value, 'json'));
</script>

<template>
    <pre
        :class="cn('overflow-auto rounded-md border bg-code p-3 font-mono text-xs leading-5', props.class)"
        :style="maxHeight ? { maxHeight } : undefined"
    ><code class="hljs" v-html="html" /></pre>
</template>
