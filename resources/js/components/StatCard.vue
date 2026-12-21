<script setup lang="ts">
import type { Component } from 'vue';

defineProps<{ label: string; value: string | number; icon?: Component; hint?: string; href?: string }>();
</script>

<template>
    <component
        :is="href ? 'Link' : 'div'"
        :href="href"
        class="group flex flex-col gap-2 rounded-lg border bg-card p-4 transition-colors"
        :class="href && 'hover:border-border-strong hover:bg-accent/40'"
    >
        <div class="flex items-center justify-between">
            <span class="label-xs">{{ label }}</span>
            <component :is="icon" v-if="icon" class="size-4 text-subtle-foreground group-hover:text-muted-foreground" />
        </div>
        <span class="text-2xl font-semibold tracking-tight text-foreground tabular-nums">{{ value }}</span>
        <span v-if="hint" class="text-xs text-muted-foreground">{{ hint }}</span>
    </component>
</template>
