<script setup lang="ts">
import { Loader2 } from '@lucide/vue';
import { ref, watch } from 'vue';
import Field from '@/components/Field.vue';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';

const props = defineProps<{
    title: string;
    description?: string;
    label?: string;
    current: string;
    /** Resolves to an error message, or null on success. */
    submit: (name: string) => Promise<string | null>;
}>();
const open = defineModel<boolean>('open', { required: true });

const name = ref('');
const error = ref<string | null>(null);
const saving = ref(false);

watch(open, (o) => {
    if (o) {
        name.value = props.current;
        error.value = null;
    }
});

async function onSubmit() {
    const n = name.value.trim();
    if (!n || n === props.current) {
        open.value = false;
        return;
    }
    if (!/^[A-Za-z_][A-Za-z0-9_]{0,62}$/.test(n)) {
        error.value = 'Use letters, digits and underscores, starting with a letter or underscore.';
        return;
    }
    saving.value = true;
    error.value = await props.submit(n);
    saving.value = false;
    if (!error.value) open.value = false;
}
</script>

<template>
    <Dialog v-model:open="open">
        <DialogContent class="sm:max-w-md">
            <form novalidate class="flex flex-col gap-4" @submit.prevent="onSubmit">
                <DialogHeader>
                    <DialogTitle>{{ title }}</DialogTitle>
                    <DialogDescription v-if="description">{{ description }}</DialogDescription>
                </DialogHeader>
                <Field :label="label ?? 'New name'" for="rename-input" :error="error">
                    <Input id="rename-input" v-model="name" autofocus autocomplete="off" class="font-mono" />
                </Field>
                <DialogFooter>
                    <Button type="button" variant="outline" @click="open = false">Cancel</Button>
                    <Button type="submit" :disabled="saving"><Loader2 v-if="saving" class="animate-spin" /> Rename</Button>
                </DialogFooter>
            </form>
        </DialogContent>
    </Dialog>
</template>
