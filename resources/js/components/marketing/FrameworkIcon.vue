<script setup lang="ts">
/** Simplified, monochrome framework marks for the code sample tabs. */
defineProps<{ name: 'react' | 'next' | 'vue' | 'svelte' | 'js' | 'node' | 'go' }>();
</script>

<template>
    <svg viewBox="0 0 32 32" class="size-6" fill="none" stroke="currentColor" aria-hidden="true">
        <template v-if="name === 'react'">
            <circle cx="16" cy="16" r="2.4" fill="currentColor" stroke="none" />
            <ellipse cx="16" cy="16" rx="12" ry="4.6" stroke-width="1.6" />
            <ellipse cx="16" cy="16" rx="12" ry="4.6" stroke-width="1.6" transform="rotate(60 16 16)" />
            <ellipse cx="16" cy="16" rx="12" ry="4.6" stroke-width="1.6" transform="rotate(120 16 16)" />
        </template>
        <template v-else-if="name === 'next'">
            <circle cx="16" cy="16" r="12" fill="currentColor" stroke="none" opacity=".85" />
            <path d="M12 21.5V10.5l9.5 13" stroke="var(--background)" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
            <path d="M20.5 10.5v7" stroke="var(--background)" stroke-width="2" stroke-linecap="round" />
        </template>
        <template v-else-if="name === 'vue'">
            <path d="M3.5 5.5h6.2L16 16.4l6.3-10.9h6.2L16 27z" fill="currentColor" stroke="none" opacity=".55" />
            <path d="M9.7 5.5h4l2.3 4 2.3-4h4L16 16.4z" fill="currentColor" stroke="none" />
        </template>
        <template v-else-if="name === 'svelte'">
            <path
                d="M24.6 7.6c-2.4-3.4-7.1-4.4-10.5-2.2L8.1 9.2a6.9 6.9 0 0 0-3.1 4.6 7.3 7.3 0 0 0 .7 4.7 6.9 6.9 0 0 0-1 2.6 7.4 7.4 0 0 0 1.3 5.6c2.4 3.4 7.1 4.4 10.5 2.2l6-3.8a6.9 6.9 0 0 0 3.1-4.6 7.3 7.3 0 0 0-.7-4.7 6.9 6.9 0 0 0 1-2.6 7.4 7.4 0 0 0-1.3-5.6z"
                stroke-width="1.8"
                stroke-linejoin="round"
            />
            <path d="M19.5 11.6l-6.6 4.2a2 2 0 0 0 .2 3.4l5.6 1.6" stroke-width="1.8" stroke-linecap="round" />
        </template>
        <template v-else-if="name === 'js'">
            <rect x="5" y="5" width="22" height="22" rx="3" fill="currentColor" stroke="none" opacity=".85" />
            <text x="25" y="24.5" text-anchor="end" font-family="var(--font-sans)" font-weight="700" font-size="10" fill="var(--background)">JS</text>
        </template>
        <template v-else-if="name === 'node'">
            <path d="M16 3.5l11 6.3v12.4L16 28.5 5 22.2V9.8z" stroke-width="1.7" stroke-linejoin="round" />
            <path d="M16 10v12M12 13.5l4-3.5 4 3.5" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" />
        </template>
        <template v-else>
            <text x="16" y="20.5" text-anchor="middle" font-family="var(--font-sans)" font-weight="800" font-style="italic" font-size="13" fill="currentColor" stroke="none">GO</text>
            <path d="M2.5 12.5h4M1.5 15.5h4M3 18.5h3" stroke-width="1.4" stroke-linecap="round" />
        </template>
    </svg>
</template>
