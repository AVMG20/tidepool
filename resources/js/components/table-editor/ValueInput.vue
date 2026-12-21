<script setup lang="ts">
import { computed } from 'vue';
import CodeEditor from '@/components/CodeEditor.vue';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Textarea } from '@/components/ui/textarea';
import type { Column } from '@/types';
import { nowISO } from './editor';

/** A typed text input for one column. The model is the raw text; `null` means SQL NULL. */
defineProps<{ column: Column; id?: string; placeholder?: string; disabled?: boolean }>();
const model = defineModel<string | null>({ required: true });

const text = computed({
    get: () => model.value ?? '',
    set: (v: string) => (model.value = v),
});

const boolValue = computed({
    get: () => (model.value === null ? 'null' : ['true', '1', 't'].includes(model.value.toLowerCase()) ? 'true' : model.value === '' ? '' : 'false'),
    set: (v: string) => (model.value = v === 'null' ? null : v),
});
const uuid = () => crypto.randomUUID();
</script>

<template>
    <div class="flex flex-col gap-1">
        <Select v-if="column.kind === 'boolean'" v-model="boolValue" :disabled="disabled">
            <SelectTrigger :id="id" class="w-full">
                <SelectValue :placeholder="placeholder ?? 'Choose…'" />
            </SelectTrigger>
            <SelectContent>
                <SelectItem value="true">true</SelectItem>
                <SelectItem value="false">false</SelectItem>
                <SelectItem v-if="!column.not_null" value="null">NULL</SelectItem>
            </SelectContent>
        </Select>
        <div
            v-else-if="column.kind === 'json' || column.kind === 'vector'"
            class="h-32 overflow-hidden rounded-md border"
            :class="disabled && 'opacity-60'"
        >
            <CodeEditor
                v-model="text"
                language="json"
                :line-numbers="false"
                :readonly="disabled"
                :label="column.name"
                :placeholder="placeholder ?? (column.kind === 'vector' ? `[0.1, 0.2, …] (${column.dimensions} numbers)` : '{ }')"
            />
        </div>
        <Textarea
            v-else-if="column.kind === 'text' && text.length > 60"
            :id="id"
            v-model="text"
            rows="3"
            :disabled="disabled"
            :placeholder="placeholder"
        />
        <div v-else class="flex gap-1.5">
            <Input
                :id="id"
                v-model="text"
                :disabled="disabled"
                :placeholder="model === null ? 'NULL' : placeholder"
                :inputmode="['integer', 'real', 'numeric'].includes(column.kind) ? 'decimal' : undefined"
                :class="['integer', 'real', 'numeric', 'uuid', 'datetime', 'date'].includes(column.kind) && 'font-mono text-xs'"
            />
            <button
                v-if="column.kind === 'datetime' || column.kind === 'date'"
                type="button"
                class="shrink-0 rounded-md border bg-surface-2 px-2 text-xs text-muted-foreground hover:bg-accent hover:text-foreground"
                :disabled="disabled"
                @click="model = nowISO(column.kind)"
            >
                Now
            </button>
            <button
                v-if="column.kind === 'uuid'"
                type="button"
                class="shrink-0 rounded-md border bg-surface-2 px-2 text-xs text-muted-foreground hover:bg-accent hover:text-foreground"
                :disabled="disabled"
                @click="model = uuid()"
            >
                Generate
            </button>
        </div>
    </div>
</template>
