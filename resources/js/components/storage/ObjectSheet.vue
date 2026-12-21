<script setup lang="ts">
import { Download, ExternalLink, Trash2 } from '@lucide/vue';
import { computed } from 'vue';
import CopyField from '@/components/CopyField.vue';
import KeyValue from '@/components/KeyValue.vue';
import { Button } from '@/components/ui/button';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { formatBytes, formatDate } from '@/lib/format';
import ObjectThumb from './ObjectThumb.vue';
import { isRenderable, objectUrl, type BucketRecord, type StoredObject } from './storage';
import TransformBuilder from './TransformBuilder.vue';

const props = defineProps<{
    object: StoredObject | null;
    bucket: BucketRecord;
    projectRef: string;
    apiUrl: string;
    token: string;
}>();
const emit = defineEmits<{ delete: [object: StoredObject] }>();
const open = defineModel<boolean>('open', { default: false });

const origin = typeof window === 'undefined' ? '' : window.location.origin;

const previewSrc = computed(() => {
    if (!props.object) return null;
    return objectUrl(origin, props.projectRef, props.bucket.name, props.object.name, {
        apikey: props.bucket.public ? undefined : props.token,
        version: props.object.etag,
    });
});

const publicUrl = computed(() =>
    props.object ? objectUrl(props.apiUrl, props.projectRef, props.bucket.name, props.object.name) : '',
);

const kind = computed(() => {
    const t = props.object?.content_type ?? '';
    if (t.startsWith('image/')) return 'image';
    if (t.startsWith('video/')) return 'video';
    if (t.startsWith('audio/')) return 'audio';
    if (t === 'application/pdf') return 'pdf';
    return 'other';
});

const fileName = computed(() => props.object?.name.split('/').pop() ?? '');
</script>

<template>
    <Sheet v-model:open="open">
        <SheetContent class="w-full gap-0 p-0 sm:max-w-xl" side="right">
            <template v-if="object">
                <SheetHeader class="border-b px-5 py-4">
                    <SheetTitle class="truncate pr-8 font-mono text-sm">{{ fileName }}</SheetTitle>
                    <SheetDescription class="truncate font-mono text-xs">{{ bucket.name }}/{{ object.name }}</SheetDescription>
                </SheetHeader>
                <div class="flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto p-5">
                    <div class="flex items-center justify-center overflow-hidden rounded-lg border bg-dots">
                        <img
                            v-if="kind === 'image'"
                            :src="previewSrc!"
                            :alt="fileName"
                            class="max-h-80 max-w-full object-contain"
                        />
                        <video v-else-if="kind === 'video'" :src="previewSrc!" controls class="max-h-80 w-full" />
                        <audio v-else-if="kind === 'audio'" :src="previewSrc!" controls class="m-6 w-full" />
                        <ObjectThumb v-else :object="object" class="h-40 w-full bg-transparent" icon-class="size-10" />
                    </div>

                    <div class="flex flex-wrap gap-2">
                        <Button variant="outline" size="sm" as-child>
                            <a :href="previewSrc!" :download="fileName"><Download /> Download</a>
                        </Button>
                        <Button variant="outline" size="sm" as-child>
                            <a :href="previewSrc!" target="_blank" rel="noreferrer"><ExternalLink /> Open</a>
                        </Button>
                        <Button variant="destructive" size="sm" class="ml-auto" @click="emit('delete', object)">
                            <Trash2 /> Delete
                        </Button>
                    </div>

                    <Tabs default-value="details">
                        <TabsList>
                            <TabsTrigger value="details">Details</TabsTrigger>
                            <TabsTrigger value="transform" :disabled="!isRenderable(object)">Image transforms</TabsTrigger>
                        </TabsList>
                        <TabsContent value="details" class="mt-4 flex flex-col gap-4">
                            <KeyValue
                                :items="[
                                    { label: 'Type', value: object.content_type, mono: true },
                                    { label: 'Size', value: `${formatBytes(object.size)} (${object.size.toLocaleString()} bytes)` },
                                    { label: 'Updated', value: formatDate(object.updated_at) },
                                    { label: 'ETag', value: object.etag ?? '—', mono: true },
                                ]"
                            />
                            <CopyField
                                :label="bucket.public ? 'Public URL' : 'URL (needs a key)'"
                                :value="publicUrl"
                                :description="
                                    bucket.public
                                        ? 'Anyone with this link can download the file.'
                                        : 'Private bucket: send Authorization: Bearer <key> or add ?apikey=<key>.'
                                "
                            />
                        </TabsContent>
                        <TabsContent value="transform" class="mt-4">
                            <TransformBuilder
                                v-if="isRenderable(object)"
                                :project-ref="projectRef"
                                :bucket="bucket.name"
                                :path="object.name"
                                :is-public="bucket.public"
                                :preview-base="origin"
                                :public-base="apiUrl"
                                :apikey="token"
                                :version="object.etag"
                            />
                        </TabsContent>
                    </Tabs>
                </div>
            </template>
        </SheetContent>
    </Sheet>
</template>
