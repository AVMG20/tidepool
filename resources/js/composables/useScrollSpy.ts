import { onBeforeUnmount, ref, type Ref } from 'vue';

/** Tracks which heading (or section) in `container` is at the top of the viewport, for "On this page" lists. */
export function useScrollSpy(
    container: Ref<HTMLElement | undefined>,
    options: { selector?: string; root?: Ref<HTMLElement | undefined>; rootMargin: string },
) {
    const activeId = ref<string | null>(null);
    let observer: IntersectionObserver | null = null;

    function observe() {
        observer?.disconnect();
        if (typeof IntersectionObserver === 'undefined' || !container.value) return;
        const targets = Array.from(container.value.querySelectorAll<HTMLElement>(options.selector ?? 'h2[id], h3[id]'));
        activeId.value = targets[0]?.id ?? null;
        observer = new IntersectionObserver(
            (entries) => {
                const visible = entries
                    .filter((e) => e.isIntersecting)
                    .sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top);
                if (visible[0]) activeId.value = (visible[0].target as HTMLElement).id;
            },
            { root: options.root?.value ?? null, rootMargin: options.rootMargin, threshold: 0 },
        );
        targets.forEach((t) => observer!.observe(t));
    }

    onBeforeUnmount(() => observer?.disconnect());

    return { activeId, observe };
}
