import { ref } from 'vue';
import { toast } from 'vue-sonner';

/** Copies text to the clipboard with a toast, and exposes a short-lived `copied` flag. */
export function useCopy() {
    const copied = ref(false);
    let timer: ReturnType<typeof setTimeout> | undefined;

    async function copy(text: string, label = 'Copied to clipboard') {
        try {
            await navigator.clipboard.writeText(text);
        } catch {
            const area = document.createElement('textarea');
            area.value = text;
            area.style.position = 'fixed';
            area.style.opacity = '0';
            document.body.appendChild(area);
            area.select();
            document.execCommand('copy');
            area.remove();
        }
        copied.value = true;
        clearTimeout(timer);
        timer = setTimeout(() => (copied.value = false), 1500);
        toast.success(label);
    }

    return { copy, copied };
}
