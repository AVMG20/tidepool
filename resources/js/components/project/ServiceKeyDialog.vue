<script setup lang="ts">
import { ref, watch } from 'vue';
import OneTimeSecret from '@/components/OneTimeSecret.vue';
import { Button } from '@/components/ui/button';
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from '@/components/ui/dialog';
import { useFlash } from '@/composables/useFlash';

/** Shows a flashed secret (flash.token) once, in a dialog that can't be missed. */
const props = withDefaults(
    defineProps<{
        title?: string;
        description?: string;
        secretTitle?: string;
        secretDescription?: string;
    }>(),
    {
        title: 'Your project is ready',
        description:
            'This is the service key for your new project. It has every scope, so keep it on servers and in agent configs, never in a browser.',
    },
);

const { token } = useFlash();
const open = ref(false);
const secret = ref('');

watch(
    token,
    (t) => {
        if (t) {
            secret.value = t;
            open.value = true;
        }
    },
    { immediate: true },
);
</script>

<template>
    <Dialog v-model:open="open">
        <DialogContent class="sm:max-w-lg" @interact-outside.prevent>
            <DialogHeader>
                <DialogTitle>{{ props.title }}</DialogTitle>
                <DialogDescription>{{ props.description }}</DialogDescription>
            </DialogHeader>
            <OneTimeSecret :value="secret" :title="secretTitle" :description="secretDescription" />
            <DialogFooter>
                <Button @click="open = false">I've stored it safely</Button>
            </DialogFooter>
        </DialogContent>
    </Dialog>
</template>
