<script setup lang="ts">
import { useForm } from '@inertiajs/vue3';
import { Loader2 } from '@lucide/vue';
import { toast } from 'vue-sonner';
import Field from '@/components/Field.vue';
import { Button } from '@/components/ui/button';
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';

const open = defineModel<boolean>('open', { default: false });
const form = useForm({ name: '' });

function submit() {
    form.clearErrors();
    if (!form.name.trim()) {
        form.setError('name', 'Give the project a name.');
        return;
    }
    form.post('/projects', {
        onSuccess: () => {
            open.value = false;
            form.reset();
        },
        onError: (errors) => {
            if (!errors.name) toast.error('Could not create the project');
        },
    });
}
</script>

<template>
    <Dialog v-model:open="open">
        <DialogContent class="sm:max-w-md">
            <form novalidate class="flex flex-col gap-5" @submit.prevent="submit">
                <DialogHeader>
                    <DialogTitle>Create a new project</DialogTitle>
                    <DialogDescription>
                        Each project gets its own Turso database, REST and realtime APIs, storage, auth and an MCP
                        server.
                    </DialogDescription>
                </DialogHeader>
                <Field label="Project name" for="project-name" :error="form.errors.name" hint="You can rename it later.">
                    <Input
                        id="project-name"
                        v-model="form.name"
                        placeholder="My app"
                        maxlength="64"
                        autocomplete="off"
                        autofocus
                        required
                    />
                </Field>
                <DialogFooter>
                    <Button type="button" variant="outline" @click="open = false">Cancel</Button>
                    <Button type="submit" :disabled="form.processing">
                        <Loader2 v-if="form.processing" class="animate-spin" />
                        Create project
                    </Button>
                </DialogFooter>
            </form>
        </DialogContent>
    </Dialog>
</template>
