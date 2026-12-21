import { reactive } from 'vue';

export interface ConfirmOptions {
    title: string;
    description?: string;
    confirmText?: string;
    cancelText?: string;
    /** Red confirm button. */
    destructive?: boolean;
    /** Ask the user to type this text before confirming (for irreversible actions). */
    typeToConfirm?: string;
}

export const confirmState = reactive<{
    open: boolean;
    options: ConfirmOptions;
    resolve: ((ok: boolean) => void) | null;
}>({
    open: false,
    options: { title: '' },
    resolve: null,
});

/** Opens the shared confirm dialog and resolves to true when the user confirms. */
export function confirm(options: ConfirmOptions): Promise<boolean> {
    confirmState.resolve?.(false);
    return new Promise((resolve) => {
        confirmState.options = options;
        confirmState.resolve = resolve;
        confirmState.open = true;
    });
}

export function useConfirm() {
    return confirm;
}
