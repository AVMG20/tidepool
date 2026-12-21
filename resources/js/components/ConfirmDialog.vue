<script setup lang="ts">
import { ref, watch } from 'vue';
import {
    AlertDialog,
    AlertDialogCancel,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
} from '@/components/ui/alert-dialog';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { confirmState } from '@/composables/useConfirm';

const typed = ref('');

watch(
    () => confirmState.open,
    (open) => {
        if (open) typed.value = '';
        if (!open && confirmState.resolve) {
            confirmState.resolve(false);
            confirmState.resolve = null;
        }
    },
);

function accept() {
    const t = confirmState.options.typeToConfirm;
    if (t && typed.value !== t) return;
    confirmState.resolve?.(true);
    confirmState.resolve = null;
    confirmState.open = false;
}
</script>

<template>
    <AlertDialog v-model:open="confirmState.open">
        <AlertDialogContent class="bg-surface sm:max-w-md">
            <form novalidate class="contents" @submit.prevent="accept">
                <AlertDialogHeader>
                    <AlertDialogTitle>{{ confirmState.options.title }}</AlertDialogTitle>
                    <AlertDialogDescription v-if="confirmState.options.description">
                        {{ confirmState.options.description }}
                    </AlertDialogDescription>
                </AlertDialogHeader>
                <div v-if="confirmState.options.typeToConfirm" class="flex flex-col gap-2">
                    <label for="confirm-typed" class="text-xs text-muted-foreground">
                        Type <span class="font-mono text-foreground">{{ confirmState.options.typeToConfirm }}</span> to
                        confirm
                    </label>
                    <Input id="confirm-typed" v-model="typed" autocomplete="off" autofocus class="font-mono" />
                </div>
                <AlertDialogFooter>
                    <AlertDialogCancel as-child>
                        <Button variant="outline" type="button">{{ confirmState.options.cancelText ?? 'Cancel' }}</Button>
                    </AlertDialogCancel>
                    <Button
                        type="submit"
                        :variant="confirmState.options.destructive ? 'destructive' : 'default'"
                        :disabled="!!confirmState.options.typeToConfirm && typed !== confirmState.options.typeToConfirm"
                    >
                        {{ confirmState.options.confirmText ?? 'Confirm' }}
                    </Button>
                </AlertDialogFooter>
            </form>
        </AlertDialogContent>
    </AlertDialog>
</template>
