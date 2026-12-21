import { usePage } from '@inertiajs/vue3';
import { computed, watch } from 'vue';
import { toast } from 'vue-sonner';

type Flash = { status?: string; token?: string } | null | undefined;

/** Reads flash data from either Inertia's page.flash or a shared `flash` prop. */
export function useFlash() {
    const page = usePage();
    const flash = computed<NonNullable<Flash>>(() => {
        const fromPage = (page as unknown as { flash?: Flash }).flash;
        const fromProps = (page.props as { flash?: Flash }).flash;
        return { ...(fromProps ?? {}), ...(fromPage ?? {}) };
    });
    const status = computed(() => {
        const s = flash.value.status ?? (page.props as { status?: unknown }).status;
        return typeof s === 'string' && s ? s : null;
    });
    const token = computed(() => (typeof flash.value.token === 'string' && flash.value.token ? flash.value.token : null));
    return { flash, status, token };
}

/** Shows the flashed status message as a toast. Call once per layout. */
export function useStatusToast() {
    const { status } = useFlash();
    watch(
        status,
        (s) => {
            if (s) toast.success(s);
        },
        { immediate: true },
    );
}
