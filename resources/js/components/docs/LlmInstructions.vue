<script setup lang="ts">
import { Check, Copy, Sparkles } from '@lucide/vue';
import { computed } from 'vue';
import CopyField from '@/components/CopyField.vue';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { useCopy } from '@/composables/useCopy';

const props = defineProps<{ base: string; slug?: string | null }>();

const index = computed(() => `${props.base}/docs/llms.txt`);
const prompt = computed(() => `Read ${index.value} and follow it when building against Tidepool.`);
const { copy, copied } = useCopy();
</script>

<template>
    <Popover>
        <PopoverTrigger as-child>
            <Button variant="outline" size="sm" aria-label="LLM instructions">
                <Sparkles class="text-brand-text" />
                <span class="hidden sm:inline">LLM instructions</span>
            </Button>
        </PopoverTrigger>
        <PopoverContent align="end" :side-offset="8" class="flex w-[min(28rem,calc(100vw-2rem))] flex-col gap-4 p-5">
            <div class="flex flex-col gap-1">
                <h2 class="text-sm font-semibold text-foreground">Build with an AI agent</h2>
                <p class="text-xs leading-5 text-muted-foreground">
                    These docs are also plain Markdown for agents. Paste this into Claude Code, Cursor or any coding
                    agent:
                </p>
            </div>

            <div class="flex items-start gap-2 rounded-lg border bg-surface-2 p-3">
                <p class="min-w-0 flex-1 font-mono text-xs leading-5 break-words text-foreground">{{ prompt }}</p>
                <Button variant="ghost" size="icon-xs" aria-label="Copy prompt" @click="copy(prompt, 'Prompt copied')">
                    <component :is="copied ? Check : Copy" />
                </Button>
            </div>

            <div class="flex flex-col gap-3">
                <CopyField :value="index" label="Docs index (llms.txt)" />
                <CopyField :value="`${base}/docs/llms-full.txt`" label="Every page in one file" />
                <CopyField v-if="slug" :value="`${base}/docs/${slug}.md`" label="This page as Markdown" />
                <CopyField :value="`${base}/skill.md`" label="Agent skill (SKILL.md)" />
            </div>

            <div class="flex flex-col gap-1 border-t pt-4">
                <h3 class="text-xs font-semibold text-foreground">Connect over MCP</h3>
                <p class="text-xs leading-5 text-muted-foreground">
                    Give the agent your project's MCP server,
                    <code class="font-mono text-foreground">{{ base }}/mcp/&lt;ref&gt;</code>, with a service key, or
                    <code class="font-mono text-foreground">{{ base }}/mcp</code> with an account token. It can then do
                    everything the dashboard can.
                    <Link href="/docs/mcp" class="text-brand-text underline-offset-4 hover:underline">Set it up</Link>
                </p>
            </div>
        </PopoverContent>
    </Popover>
</template>
