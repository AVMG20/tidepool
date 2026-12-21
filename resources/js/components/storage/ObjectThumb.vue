<script setup lang="ts">
import { File, FileArchive, FileAudio, FileCode, FileJson, FileText, FileVideo, Image as ImageIcon } from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import { cn } from '@/lib/utils';
import { isRenderable, type StoredObject } from './storage';

const props = defineProps<{ object: StoredObject; src?: string | null; class?: string; iconClass?: string }>();

const failed = ref(false);
watch(
    () => props.src,
    () => (failed.value = false),
);

const icon = computed(() => {
    const t = props.object.content_type;
    if (t.startsWith('image/')) return ImageIcon;
    if (t.startsWith('video/')) return FileVideo;
    if (t.startsWith('audio/')) return FileAudio;
    if (t.includes('json')) return FileJson;
    if (t.includes('zip') || t.includes('tar') || t.includes('gzip')) return FileArchive;
    if (t.includes('javascript') || t.includes('html') || t.includes('css') || t.includes('xml')) return FileCode;
    if (t.startsWith('text/') || t.includes('pdf')) return FileText;
    return File;
});

const showImage = computed(() => !!props.src && !failed.value && (isRenderable(props.object) || props.object.content_type === 'image/svg+xml'));
</script>

<template>
    <div :class="cn('flex items-center justify-center overflow-hidden bg-surface-2', props.class)">
        <img
            v-if="showImage"
            :src="src!"
            :alt="object.name"
            loading="lazy"
            decoding="async"
            class="size-full object-cover"
            @error="failed = true"
        />
        <component :is="icon" v-else :class="cn('size-6 text-subtle-foreground', iconClass)" :stroke-width="1.5" />
    </div>
</template>
