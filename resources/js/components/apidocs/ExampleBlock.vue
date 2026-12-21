<script setup lang="ts">
import { computed } from 'vue';
import CodeBlock from '@/components/CodeBlock.vue';
import type { Example } from './examples';
import DocText from './DocText.vue';

const props = defineProps<{ example: Example; lang: 'js' | 'curl' }>();

/** cURL falls back to the JS variant when a section has only one (Go code, payloads, configs). */
const useCurl = computed(() => props.lang === 'curl' && !!props.example.curl);
const code = computed(() => (useCurl.value ? props.example.curl : props.example.js));
const language = computed(() =>
    useCurl.value ? (props.example.curlLang ?? 'bash') : (props.example.jsLang ?? 'typescript'),
);
const title = computed(() =>
    useCurl.value ? (props.example.curlTitle ?? 'cURL') : (props.example.jsTitle ?? 'JavaScript'),
);
</script>

<template>
    <section :id="example.id" class="flex scroll-mt-6 flex-col gap-3 pt-10">
        <div class="flex flex-wrap items-center gap-2">
            <h2 class="text-lg font-semibold tracking-tight text-foreground">
                <a :href="`#${example.id}`" class="group inline-flex items-center gap-2">
                    {{ example.title }}
                    <span class="text-subtle-foreground opacity-0 transition-opacity group-hover:opacity-100" aria-hidden="true">#</span>
                </a>
            </h2>
            <span
                v-if="example.scope"
                class="rounded border bg-secondary px-1.5 py-px font-mono text-[10px] text-muted-foreground"
                :title="`Needs a key with the ${example.scope} scope`"
                >{{ example.scope }}</span
            >
        </div>
        <DocText :source="example.text" />
        <CodeBlock v-if="code" :code="code" :language="language" :title="title" class="min-w-0" />
    </section>
</template>
