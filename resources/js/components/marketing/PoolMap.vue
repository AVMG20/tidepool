<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue';
import { point } from './depth';
import DepthContours from './DepthContours.vue';

/**
 * One project's database with its real endpoints as soundings on the contours
 * around it. Inserting a row sends a ripple out and shows which of them react.
 */
const soundings = [
    { path: '/rest/v1', href: '/docs/rest', ring: 6, angle: -152, note: '201 created', delay: 200 },
    { path: '/auth/v1', href: '/docs/auth', ring: 7, angle: -84 },
    { path: '/realtime/v1', href: '/docs/realtime', ring: 5, angle: -22, note: 'change sent', delay: 1000 },
    { path: '/storage/v1', href: '/docs/storage', ring: 7, angle: 36 },
    { path: '/functions/v1', href: '/docs/functions', ring: 7, angle: 92, note: 'hook ran', delay: 600 },
    { path: '/mcp', href: '/docs/mcp', ring: 7, angle: 152 },
].map((s) => {
    const [x, y] = point(s.ring, (s.angle * Math.PI) / 180);
    return { ...s, style: { left: `${x / 10}%`, top: `${y / 10}%` } };
});

const active = ref<number | null>(null);
const wave = ref(0);

let timer: ReturnType<typeof setTimeout> | undefined;
onMounted(() => {
    if (matchMedia('(prefers-reduced-motion: reduce)').matches) return;
    timer = setTimeout(() => (wave.value ||= 1), 2200);
});
onBeforeUnmount(() => clearTimeout(timer));
</script>

<template>
    <div class="relative">
        <DepthContours :active="active" :wave="wave">
            <button
                type="button"
                class="group cursor-pointer rounded-full p-2 outline-none focus-visible:ring-2 focus-visible:ring-brand sm:p-6"
                @click="wave++"
            >
                <span class="block text-sm font-medium sm:text-base">&lt;ref&gt;.db</span>
                <span
                    class="mt-1 hidden text-xs whitespace-nowrap text-foreground/75 underline decoration-brand/60 underline-offset-4 group-hover:text-foreground group-hover:decoration-brand sm:block"
                    >insert a row</span
                >
            </button>
        </DepthContours>

        <ul aria-label="Endpoints around each project">
            <li v-for="s in soundings" :key="s.path" class="absolute -translate-1/2" :style="s.style">
                <Link
                    :href="s.href"
                    class="flex items-center gap-2 rounded-full bg-background px-3 py-1.5 font-mono text-[11px] whitespace-nowrap text-foreground ring-1 ring-brand/40 transition-shadow outline-none hover:ring-brand focus-visible:ring-2 focus-visible:ring-brand sm:text-[13px]"
                    @mouseenter="active = s.ring"
                    @mouseleave="active = null"
                    @focus="active = s.ring"
                    @blur="active = null"
                >
                    <span class="size-1.5 rounded-full bg-brand" aria-hidden="true" />{{ s.path }}
                </Link>
                <span
                    v-if="wave && s.note"
                    :key="wave"
                    class="note pointer-events-none absolute top-full left-1/2 mt-2 font-mono text-[11px] font-medium whitespace-nowrap text-brand-text sm:text-xs"
                    :style="{ animationDelay: `${s.delay}ms` }"
                    >{{ s.note }}</span
                >
            </li>
        </ul>
    </div>
</template>

<style scoped>
.note {
    translate: -50% 0;
    animation: note 3.5s both;
}
@keyframes note {
    0%,
    100% {
        opacity: 0;
    }
    10%,
    80% {
        opacity: 1;
    }
}
</style>
