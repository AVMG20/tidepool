import { router } from '@inertiajs/vue3';
import { ref } from 'vue';
import { toast } from 'vue-sonner';
import { useApi } from '@/composables/useApi';

/** Switches the current project's dashboard features and refreshes the sidebar. */
export function useFeatures() {
    const api = useApi();
    const saving = ref<string | null>(null);

    async function setFeature(key: string, on: boolean) {
        saving.value = key;
        const res = await api.patch('/features', { [key]: on });
        if (res.error) {
            saving.value = null;
            toast.error('Could not change the feature', { description: res.error.message });
            return;
        }
        router.reload({ only: ['project'], onFinish: () => (saving.value = null) });
    }

    return { saving, setFeature };
}
