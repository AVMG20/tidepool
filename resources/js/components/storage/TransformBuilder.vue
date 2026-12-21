<script setup lang="ts">
import type { TransformOptions } from '@tidepool/js';
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue';
import CodeBlock from '@/components/CodeBlock.vue';
import CopyField from '@/components/CopyField.vue';
import Field from '@/components/Field.vue';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group';
import { objectUrl } from './storage';

const props = defineProps<{
    projectRef: string;
    bucket: string;
    path: string;
    isPublic: boolean;
    /** Origin used for the live preview (this dashboard). */
    previewBase: string;
    /** Public origin used for the copyable URL (APP_URL). */
    publicBase: string;
    apikey: string;
    version?: string;
}>();

const form = reactive({
    width: '400',
    height: '',
    format: 'webp' as 'original' | 'webp' | 'jpeg' | 'png',
    quality: 80,
    fit: 'cover' as 'cover' | 'contain' | 'fill',
});

const transform = computed<TransformOptions>(() => {
    const t: TransformOptions = { fit: form.fit, quality: form.quality };
    const w = parseInt(form.width, 10);
    const h = parseInt(form.height, 10);
    if (w > 0) t.width = w;
    if (h > 0) t.height = h;
    if (form.format !== 'original') t.format = form.format;
    return t;
});

const publicUrl = computed(() =>
    objectUrl(props.publicBase, props.projectRef, props.bucket, props.path, {
        transform: transform.value,
        apikey: props.isPublic ? undefined : 'YOUR_KEY',
    }),
);

// Debounce the preview so typing a width doesn't fire a render per keystroke.
const previewUrl = ref('');
let timer: ReturnType<typeof setTimeout> | undefined;
watch(
    () => [transform.value, props.path, props.version] as const,
    () => {
        clearTimeout(timer);
        timer = setTimeout(() => {
            previewUrl.value = objectUrl(props.previewBase, props.projectRef, props.bucket, props.path, {
                transform: transform.value,
                apikey: props.isPublic ? undefined : props.apikey,
                version: props.version,
            });
        }, 300);
    },
    { immediate: true, deep: true },
);

const loading = ref(true);
const failed = ref(false);
const slow = ref(false);
let slowTimer: ReturnType<typeof setTimeout> | undefined;
watch(previewUrl, () => {
    loading.value = true;
    failed.value = false;
    slow.value = false;
    clearTimeout(slowTimer);
    slowTimer = setTimeout(() => (slow.value = loading.value), 15000);
});
onBeforeUnmount(() => {
    clearTimeout(timer);
    clearTimeout(slowTimer);
});

/** A cached image can be complete before Vue sees its load event. */
function checkComplete(el: unknown) {
    const img = el as HTMLImageElement | null;
    if (img?.complete) {
        if (img.naturalWidth > 0) loading.value = false;
        else if (img.currentSrc) {
            loading.value = false;
            failed.value = true;
        }
    }
}

function onLoaded() {
    loading.value = false;
    slow.value = false;
    clearTimeout(slowTimer);
}

function onFailed() {
    onLoaded();
    failed.value = true;
}

const snippet = computed(() => {
    const t = Object.entries(transform.value)
        .map(([k, v]) => `${k}: ${typeof v === 'string' ? `'${v}'` : v}`)
        .join(', ');
    if (props.isPublic) {
        return `const { data } = tp.storage
  .from('${props.bucket}')
  .getPublicUrl('${props.path}', {
    transform: { ${t} },
  })

img.src = data.publicUrl`;
    }
    return `// Private bucket: download the render with your key
const { data: blob, error } = await tp.storage
  .from('${props.bucket}')
  .download('${props.path}', {
    transform: { ${t} },
  })

img.src = URL.createObjectURL(blob)`;
});
</script>

<template>
    <div class="flex flex-col gap-4">
        <div class="grid grid-cols-2 gap-3">
            <Field label="Width" for="tf-width">
                <Input id="tf-width" v-model="form.width" type="number" min="1" max="4096" placeholder="auto" />
            </Field>
            <Field label="Height" for="tf-height">
                <Input id="tf-height" v-model="form.height" type="number" min="1" max="4096" placeholder="auto" />
            </Field>
            <Field label="Format">
                <Select v-model="form.format">
                    <SelectTrigger class="w-full" aria-label="Format"><SelectValue /></SelectTrigger>
                    <SelectContent>
                        <SelectItem value="original">Original</SelectItem>
                        <SelectItem value="webp">WebP</SelectItem>
                        <SelectItem value="jpeg">JPEG</SelectItem>
                        <SelectItem value="png">PNG</SelectItem>
                    </SelectContent>
                </Select>
            </Field>
            <Field label="Fit">
                <ToggleGroup
                    :model-value="form.fit"
                    type="single"
                    variant="outline"
                    size="sm"
                    class="w-full"
                    @update:model-value="(v) => v && (form.fit = v as typeof form.fit)"
                >
                    <ToggleGroupItem value="cover" class="flex-1 text-xs">cover</ToggleGroupItem>
                    <ToggleGroupItem value="contain" class="flex-1 text-xs">contain</ToggleGroupItem>
                    <ToggleGroupItem value="fill" class="flex-1 text-xs">fill</ToggleGroupItem>
                </ToggleGroup>
            </Field>
            <Field class="col-span-2" label="Quality" for="tf-quality">
                <template #aside><span class="font-mono text-xs text-foreground tabular-nums">{{ form.quality }}</span></template>
                <input
                    id="tf-quality"
                    v-model.number="form.quality"
                    type="range"
                    min="1"
                    max="100"
                    class="h-1.5 w-full cursor-pointer accent-[var(--brand)]"
                    :disabled="form.format === 'png'"
                />
            </Field>
        </div>

        <div class="relative flex min-h-40 items-center justify-center overflow-hidden rounded-md border bg-dots p-3">
            <img
                v-if="previewUrl && !failed"
                :key="previewUrl"
                :src="previewUrl"
                alt="Transformed preview"
                class="max-h-72 max-w-full rounded border object-contain"
                :ref="checkComplete"
                @load="onLoaded"
                @error="onFailed"
            />
            <div v-if="failed" class="flex flex-col items-center gap-1 text-center text-xs">
                <p class="text-destructive">The renderer could not produce this image.</p>
                <p class="text-muted-foreground">Check that the file is an image and the size and format are valid.</p>
            </div>
            <span
                v-if="loading && !failed"
                class="absolute top-2 right-2 rounded bg-background/80 px-1.5 py-0.5 text-[10px] text-muted-foreground"
                >{{ slow ? 'Still rendering… large images take a moment' : 'Rendering…' }}</span
            >
        </div>

        <CopyField label="Render URL" :value="publicUrl" />
        <p v-if="!isPublic" class="-mt-2 text-xs text-muted-foreground">
            This bucket is private: replace <code class="font-mono">YOUR_KEY</code> with a key that has
            <code class="font-mono">data:read</code>, or send it as a Bearer header.
        </p>
        <CodeBlock :code="snippet" language="typescript" title="JS client" />
    </div>
</template>
