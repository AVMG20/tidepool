<script setup lang="ts">
import { Loader2 } from '@lucide/vue';
import { onMounted, reactive, ref } from 'vue';
import { toast } from 'vue-sonner';
import Field from '@/components/Field.vue';
import { Button } from '@/components/ui/button';
import { Switch } from '@/components/ui/switch';
import { Textarea } from '@/components/ui/textarea';
import { useApi } from '@/composables/useApi';
import type { ProjectOAuthProvider } from '@/types';

const api = useApi();
const loading = ref(true);
const providers = ref<ProjectOAuthProvider[]>([]);
const toggling = ref<string | null>(null);
const redirects = reactive({ urls: '', allowLocalhost: false });
const saving = ref(false);
const error = ref<string | null>(null);

onMounted(async () => {
    const [list, settings] = await Promise.all([
        api.get<{ providers: ProjectOAuthProvider[] }>('/auth/providers'),
        api.get<{ redirect_urls: string[]; allow_localhost: boolean }>('/auth/redirect-urls'),
    ]);
    loading.value = false;
    if (list.data) providers.value = list.data.providers;
    if (settings.data) {
        redirects.urls = settings.data.redirect_urls.join('\n');
        redirects.allowLocalhost = settings.data.allow_localhost;
    }
    const failed = list.error ?? settings.error;
    if (failed) toast.error(failed.message);
});

async function setEnabled(p: ProjectOAuthProvider, enabled: boolean) {
    toggling.value = p.slug;
    const res = await api.put<ProjectOAuthProvider>(`/auth/providers/${encodeURIComponent(p.slug)}`, { enabled });
    toggling.value = null;
    if (res.error) {
        toast.error(res.error.message);
        return;
    }
    p.enabled = enabled;
    toast.success(`${p.name} sign-in ${enabled ? 'enabled' : 'disabled'}`);
}

async function saveRedirects() {
    error.value = null;
    saving.value = true;
    const res = await api.put('/auth/redirect-urls', {
        redirect_urls: redirects.urls.split(/\s+/).filter(Boolean),
        allow_localhost: redirects.allowLocalhost,
    });
    saving.value = false;
    if (res.error) {
        error.value = res.error.message;
        return;
    }
    toast.success('Redirect URLs saved');
}
</script>

<template>
    <section aria-labelledby="oauth-heading" class="flex flex-col gap-4 rounded-lg border bg-card p-4">
        <div>
            <h2 id="oauth-heading" class="text-sm font-medium">Social sign-in</h2>
            <p class="mt-1 text-xs text-muted-foreground">
                Let users sign in with your
                <Link href="/account/oauth" class="text-brand-text hover:underline">OAuth connections</Link>.
            </p>
        </div>

        <div v-if="loading" class="flex items-center gap-2 text-xs text-muted-foreground">
            <Loader2 class="size-3.5 animate-spin" /> Loading…
        </div>
        <template v-else>
            <p v-if="providers.length === 0" class="text-xs text-muted-foreground">
                You have no OAuth connections yet.
                <Link href="/account/oauth" class="text-brand-text hover:underline">Add one</Link>
                to enable it here.
            </p>
            <ul v-else class="flex flex-col divide-y rounded-md border">
                <li v-for="p in providers" :key="p.slug" class="flex items-center justify-between gap-3 px-3 py-2">
                    <div class="flex min-w-0 flex-col">
                        <span class="truncate text-sm">{{ p.name }}</span>
                        <span class="font-mono text-[11px] text-muted-foreground">provider: '{{ p.slug }}'</span>
                    </div>
                    <Switch
                        :model-value="p.enabled"
                        :disabled="toggling === p.slug"
                        :aria-label="`${p.enabled ? 'Disable' : 'Enable'} ${p.name}`"
                        @update:model-value="setEnabled(p, $event)"
                    />
                </li>
            </ul>

            <form novalidate class="flex flex-col gap-3" @submit.prevent="saveRedirects">
                <Field
                    label="Redirect URLs"
                    for="oauth-redirects"
                    :error="error"
                    hint="One per line. After sign-in, users go back only to these URLs or paths below them."
                >
                    <Textarea
                        id="oauth-redirects"
                        v-model="redirects.urls"
                        rows="3"
                        class="font-mono text-xs"
                        placeholder="https://app.example.com/auth/callback"
                    />
                </Field>
                <label class="flex items-center justify-between gap-3 text-xs text-muted-foreground">
                    Also allow http://localhost during development
                    <Switch v-model="redirects.allowLocalhost" aria-label="Allow localhost redirects" />
                </label>
                <Button type="submit" variant="outline" size="sm" class="self-end" :disabled="saving">
                    <Loader2 v-if="saving" class="animate-spin" />
                    Save redirect URLs
                </Button>
            </form>
        </template>
    </section>
</template>
