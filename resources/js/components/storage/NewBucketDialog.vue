<script setup lang="ts">
import { router, usePage } from '@inertiajs/vue3';
import { Loader2 } from '@lucide/vue';
import { ref, watch } from 'vue';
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
import { Switch } from '@/components/ui/switch';
import { useApi } from '@/composables/useApi';
import type { ProjectProps } from '@/types';
import type { BucketRecord } from './storage';

const open = defineModel<boolean>('open', { default: false });
const page = usePage<ProjectProps>();
const api = useApi();

const name = ref('');
const isPublic = ref(false);
const sizeLimit = ref('');
const mimeTypes = ref('');
const error = ref<string | null>(null);
const busy = ref(false);

watch(open, (o) => {
    if (o) {
        name.value = '';
        isPublic.value = false;
        sizeLimit.value = '';
        mimeTypes.value = '';
        error.value = null;
    }
});

async function submit() {
    error.value = null;
    const n = name.value.trim();
    if (!/^[a-z0-9][a-z0-9._-]{0,62}$/i.test(n)) {
        error.value = 'Use letters, digits, dots, dashes and underscores (start with a letter or digit).';
        return;
    }
    busy.value = true;
    const body: Record<string, unknown> = { name: n, public: isPublic.value };
    const mb = Number(sizeLimit.value);
    if (sizeLimit.value && mb > 0) body.file_size_limit = Math.round(mb * 1024 * 1024);
    const types = mimeTypes.value
        .split(',')
        .map((t) => t.trim())
        .filter(Boolean);
    if (types.length) body.allowed_mime_types = types;
    const res = await api.post<BucketRecord>('/buckets', body);
    busy.value = false;
    if (res.error) {
        error.value = res.error.message;
        return;
    }
    toast.success(`Bucket ${res.data.name} created`);
    open.value = false;
    router.visit(`/project/${page.props.project.ref}/storage/${encodeURIComponent(res.data.name)}`);
}
</script>

<template>
    <Dialog v-model:open="open">
        <DialogContent class="sm:max-w-md">
            <form class="flex flex-col gap-5" @submit.prevent="submit">
                <DialogHeader>
                    <DialogTitle>New bucket</DialogTitle>
                    <DialogDescription>
                        A bucket is a folder of files with its own access rule. Files in public buckets can be read by
                        anyone with the URL.
                    </DialogDescription>
                </DialogHeader>
                <Field label="Name" for="bucket-name" :error="error" hint="For example avatars, uploads or product-images.">
                    <Input id="bucket-name" v-model="name" autocomplete="off" autofocus placeholder="avatars" class="font-mono" />
                </Field>
                <label
                    for="bucket-public"
                    class="flex cursor-pointer items-start justify-between gap-4 rounded-md border bg-surface-2 p-3"
                >
                    <span class="flex flex-col gap-0.5">
                        <span class="text-sm font-medium text-foreground">Public bucket</span>
                        <span class="text-xs text-muted-foreground">
                            Anyone can download files and image renders without a key. Uploads and deletes still need
                            one.
                        </span>
                    </span>
                    <Switch id="bucket-public" v-model="isPublic" />
                </label>
                <div class="grid gap-4 sm:grid-cols-2">
                    <Field label="Max file size (MB)" for="bucket-size" optional>
                        <Input id="bucket-size" v-model="sizeLimit" type="number" min="0" step="any" placeholder="No limit" />
                    </Field>
                    <Field label="Allowed types" for="bucket-types" optional>
                        <Input id="bucket-types" v-model="mimeTypes" placeholder="image/*, application/pdf" />
                    </Field>
                </div>
                <DialogFooter>
                    <Button type="button" variant="outline" @click="open = false">Cancel</Button>
                    <Button type="submit" :disabled="busy || !name.trim()">
                        <Loader2 v-if="busy" class="animate-spin" /> Create bucket
                    </Button>
                </DialogFooter>
            </form>
        </DialogContent>
    </Dialog>
</template>
