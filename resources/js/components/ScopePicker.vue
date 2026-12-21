<script setup lang="ts">
import { Checkbox } from '@/components/ui/checkbox';
import { SCOPE_INFO } from '@/lib/scopes';

const props = defineProps<{ scopes: string[]; idPrefix?: string }>();
const model = defineModel<string[]>({ required: true });

function toggle(scope: string, on: boolean | 'indeterminate') {
    const set = new Set(model.value);
    if (on === true) set.add(scope);
    else set.delete(scope);
    model.value = props.scopes.filter((s) => set.has(s));
}

const allOn = () => props.scopes.every((s) => model.value.includes(s));
</script>

<template>
    <fieldset class="flex flex-col gap-1">
        <legend class="sr-only">Scopes</legend>
        <div class="mb-1 flex items-center justify-between">
            <span class="text-xs font-medium text-muted-foreground">Scopes</span>
            <button
                type="button"
                class="text-xs text-muted-foreground hover:text-foreground"
                @click="model = allOn() ? [] : [...scopes]"
            >
                {{ allOn() ? 'Clear all' : 'Select all' }}
            </button>
        </div>
        <div class="grid gap-px overflow-hidden rounded-md border bg-border sm:grid-cols-2">
            <label
                v-for="scope in scopes"
                :key="scope"
                :for="`${idPrefix ?? 'scope'}-${scope}`"
                class="flex cursor-pointer items-start gap-2.5 bg-surface-2 px-3 py-2 hover:bg-accent"
            >
                <Checkbox
                    :id="`${idPrefix ?? 'scope'}-${scope}`"
                    class="mt-0.5"
                    :model-value="model.includes(scope)"
                    @update:model-value="toggle(scope, $event)"
                />
                <span class="flex min-w-0 flex-col">
                    <span class="font-mono text-xs text-foreground">{{ scope }}</span>
                    <span class="text-[11px] leading-4 text-muted-foreground">{{ SCOPE_INFO[scope] ?? '' }}</span>
                </span>
            </label>
        </div>
    </fieldset>
</template>
