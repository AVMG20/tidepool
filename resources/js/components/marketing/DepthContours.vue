<script setup lang="ts">
/** The tide pool as a depth chart. The default slot sits in the deepest contour. */
import { contours, RINGS } from './depth';

/** Each new `wave` number sends a ripple out from the middle. */
defineProps<{ active?: number | null; wave?: number }>();
</script>

<template>
    <div class="relative aspect-square">
        <svg viewBox="0 0 1000 1000" class="absolute inset-0 size-full overflow-visible" aria-hidden="true">
            <path
                v-for="ring in RINGS"
                :key="ring"
                :d="contours[RINGS - ring]"
                :class="['contour', { index: (RINGS - ring) % 5 === 0, active: active === RINGS - ring }, wave && `wave-${wave % 2}`]"
                :style="{ '--ring': RINGS - ring }"
            />
        </svg>
        <div class="absolute top-1/2 left-1/2 -translate-1/2 text-center font-mono text-foreground"><slot /></div>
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
/* Two names for one ripple, so that a new wave restarts it. */
.contour.wave-0 {
    animation: ripple-0 900ms calc(var(--ring) * 70ms) ease-out;
}
.contour.wave-1 {
    animation: ripple-1 900ms calc(var(--ring) * 70ms) ease-out;
}
@keyframes ripple-0 {
    30% {
        stroke-width: 4;
        stroke-opacity: calc(1 - var(--ring) * 0.035);
    }
}
@keyframes ripple-1 {
    30% {
        stroke-width: 4;
        stroke-opacity: calc(1 - var(--ring) * 0.035);
    }
}
@keyframes surface {
    from {
        opacity: 0;
    }
}
@media (prefers-reduced-motion: reduce) {
    .contour[class] {
        animation: none;
    }
}
</style>
