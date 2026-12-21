<script setup lang="ts">
import { ref } from 'vue';

/**
 * The tide pool, drawn as a depth chart: one database file at the bottom and
 * a project's real endpoints as soundings on the contours around it.
 */

const RINGS = 24;
const CENTER = 500;

/** A point on contour `ring`, in the 1000 × 1000 viewBox. */
function point(ring: number, angle: number): [number, number] {
    const radius = 104 + 34 * ring + 1.1 * ring * ring;
    const drift = ring * 0.07;
    const wobble =
        1 +
        0.085 * Math.sin(2 * angle + 0.6 + drift) +
        0.055 * Math.sin(3 * angle + 2.1 - drift) +
        0.022 * Math.sin(5 * angle + 4 + drift);
    return [CENTER + radius * wobble * Math.cos(angle), CENTER + radius * wobble * Math.sin(angle)];
}

const contours = Array.from({ length: RINGS }, (_, ring) => {
    const points = Array.from({ length: 90 }, (_, i) =>
        point(ring, (i / 90) * 2 * Math.PI)
            .map((n) => n.toFixed(1))
            .join(' '),
    );
    return `M${points.join('L')}Z`;
});

const soundings = [
    { path: '/rest/v1', href: '/docs/rest', ring: 6, angle: -152 },
    { path: '/auth/v1', href: '/docs/auth', ring: 7, angle: -84 },
    { path: '/realtime/v1', href: '/docs/realtime', ring: 5, angle: -22 },
    { path: '/storage/v1', href: '/docs/storage', ring: 7, angle: 36 },
    { path: '/functions/v1', href: '/docs/functions', ring: 7, angle: 92 },
    { path: '/mcp', href: '/docs/mcp', ring: 7, angle: 152 },
].map((s) => {
    const [x, y] = point(s.ring, (s.angle * Math.PI) / 180);
    return { ...s, style: { left: `${x / 10}%`, top: `${y / 10}%` } };
});

const active = ref<number | null>(null);
</script>

<template>
    <div class="relative aspect-square">
        <svg viewBox="0 0 1000 1000" class="absolute inset-0 size-full overflow-visible" aria-hidden="true">
            <path
                v-for="ring in RINGS"
                :key="ring"
                :d="contours[RINGS - ring]"
                :class="['contour', { index: (RINGS - ring) % 5 === 0, active: active === RINGS - ring }]"
                :style="{ '--ring': RINGS - ring }"
            />
        </svg>

        <p class="absolute top-1/2 left-1/2 -translate-1/2 text-center font-mono text-foreground">
            <span class="block text-sm font-medium sm:text-base">&lt;ref&gt;.db</span>
            <span class="mt-0.5 hidden text-xs text-foreground/75 sm:block">your project</span>
        </p>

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
            </li>
        </ul>
    </div>
</template>

<style scoped>
.contour {
    fill: color-mix(in oklab, var(--brand) calc(7% - var(--ring) * 0.55%), transparent);
    stroke: var(--brand);
    stroke-opacity: calc(0.5 - var(--ring) * 0.019);
    transition: stroke-opacity 200ms;
    animation: surface 700ms calc(var(--ring) * 45ms) ease-out backwards;
}
.contour.index {
    stroke-width: 2;
}
.contour.active {
    stroke-width: 3;
    stroke-opacity: 1;
}
@keyframes surface {
    from {
        opacity: 0;
    }
}
@media (prefers-reduced-motion: reduce) {
    .contour {
        animation: none;
    }
}
</style>
