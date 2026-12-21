<script setup lang="ts">
import { router, usePage } from '@inertiajs/vue3';
import { Copy, Loader2, MoreHorizontal, Pencil, Plus, Trash2 } from '@lucide/vue';
import { computed, ref } from 'vue';
import { toast } from 'vue-sonner';
import Field from '@/components/Field.vue';
import OAuthProviderDialog from '@/components/project/OAuthProviderDialog.vue';
import { Button } from '@/components/ui/button';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuLabel,
    DropdownMenuSeparator,
    DropdownMenuSub,
    DropdownMenuSubContent,
    DropdownMenuSubTrigger,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Switch } from '@/components/ui/switch';
import { Textarea } from '@/components/ui/textarea';
import { useApi } from '@/composables/useApi';
import { confirm } from '@/composables/useConfirm';
import type { AuthRedirects, OAuthProvider, OAuthProviderElsewhere, Project, ProjectSummary } from '@/types';

const props = defineProps<{
    project: Project;
    providers: OAuthProvider[];
    /** The providers of the user's other projects. */
    elsewhere: OAuthProviderElsewhere[];
    callbackUrl: string;
    redirects: AuthRedirects;
}>();

const api = useApi();
const page = usePage<{ projects: ProjectSummary[] }>();
const others = computed(() => page.props.projects.filter((p) => p.ref !== props.project.ref));

/** The other projects with the providers this project doesn't have yet. */
const copyable = computed(() =>
    others.value
        .map((project) => ({
            project,
            providers: props.elsewhere.filter(
                (e) => e.project === project.ref && !props.providers.some((p) => p.slug === e.slug),
            ),
        }))
        .filter((group) => group.providers.length > 0),
);

const dialogOpen = ref(false);
const editing = ref<OAuthProvider | null>(null);

function openDialog(p: OAuthProvider | null) {
    editing.value = p;
    dialogOpen.value = true;
}

const path = (p: OAuthProvider) => `/auth/providers/${encodeURIComponent(p.slug)}`;
const reload = () => router.reload({ only: ['providers'] });

const toggling = ref<string | null>(null);

async function setEnabled(p: OAuthProvider, enabled: boolean) {
    toggling.value = p.slug;
    const res = await api.patch<OAuthProvider>(path(p), { enabled });
    toggling.value = null;
    if (res.error) {
        toast.error(res.error.message);
        return;
    }
    toast.success(`${p.name} sign-in ${enabled ? 'enabled' : 'disabled'}`);
    reload();
}

async function remove(p: OAuthProvider) {
    const ok = await confirm({
        title: `Delete “${p.name}”?`,
        description:
            'Users can no longer sign in with it. Their accounts and sessions stay, and copies in other projects are not touched.',
        confirmText: 'Delete provider',
        destructive: true,
    });
    if (!ok) return;
    const res = await api.del(path(p));
    if (res.error) {
        toast.error(res.error.message);
        return;
    }
    toast.success(`Deleted ${p.name}`);
    reload();
}

const has = (project: string, slug: string) => props.elsewhere.some((e) => e.project === project && e.slug === slug);

function copy(from: string, to: string, provider: string) {
    router.post(
        `/project/${to}/auth/provider-copies`,
        { from, provider },
        { preserveScroll: true, onError: (errors) => toast.error(errors.provider ?? 'Could not copy the provider') },
    );
}

const redirectUrls = ref(props.redirects.redirect_urls.join('\n'));
const allowLocalhost = ref(props.redirects.allow_localhost);
const saving = ref(false);
const error = ref<string | null>(null);

async function saveRedirects() {
    error.value = null;
    saving.value = true;
    const res = await api.put('/auth/redirect-urls', {
        redirect_urls: redirectUrls.value.split(/\s+/).filter(Boolean),
        allow_localhost: allowLocalhost.value,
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
                Let users sign in with GitHub, Google, Discord or any OAuth provider.
                <Link href="/docs/oauth" class="text-brand-text hover:underline">Guide</Link>
            </p>
        </div>

        <ul v-if="providers.length" class="flex flex-col divide-y rounded-md border">
            <li v-for="p in providers" :key="p.id" class="flex items-center gap-2 py-2 pr-1.5 pl-3">
                <div class="flex min-w-0 flex-1 flex-col">
                    <span class="truncate text-sm">{{ p.name }}</span>
                    <span class="truncate font-mono text-[11px] text-muted-foreground">provider: '{{ p.slug }}'</span>
                </div>
                <Switch
                    :model-value="p.enabled"
                    :disabled="toggling === p.slug"
                    :aria-label="`${p.enabled ? 'Disable' : 'Enable'} ${p.name}`"
                    @update:model-value="setEnabled(p, $event)"
                />
                <DropdownMenu>
                    <DropdownMenuTrigger as-child>
                        <Button variant="ghost" size="icon-sm" :aria-label="`Actions for ${p.name}`"
                            ><MoreHorizontal
                        /></Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end" class="w-48">
                        <DropdownMenuItem @select="openDialog(p)"><Pencil /> Edit</DropdownMenuItem>
                        <DropdownMenuSub v-if="others.length">
                            <DropdownMenuSubTrigger><Copy /> Copy to project</DropdownMenuSubTrigger>
                            <DropdownMenuSubContent class="max-h-72 w-52 overflow-y-auto">
                                <DropdownMenuItem
                                    v-for="o in others"
                                    :key="o.ref"
                                    :disabled="has(o.ref, p.slug)"
                                    @select="copy(project.ref, o.ref, p.slug)"
                                >
                                    <span class="min-w-0 flex-1 truncate">{{ o.name }}</span>
                                    <span v-if="has(o.ref, p.slug)" class="text-xs">has it</span>
                                </DropdownMenuItem>
                            </DropdownMenuSubContent>
                        </DropdownMenuSub>
                        <DropdownMenuSeparator />
                        <DropdownMenuItem variant="destructive" @select="remove(p)"><Trash2 /> Delete</DropdownMenuItem>
                    </DropdownMenuContent>
                </DropdownMenu>
            </li>
        </ul>

        <div class="flex flex-wrap gap-2">
            <Button variant="outline" size="sm" @click="openDialog(null)"><Plus /> Add provider</Button>
            <DropdownMenu v-if="copyable.length">
                <DropdownMenuTrigger as-child>
                    <Button variant="outline" size="sm"><Copy /> Copy from project</Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="start" class="max-h-80 w-56 overflow-y-auto">
                    <template v-for="group in copyable" :key="group.project.ref">
                        <DropdownMenuLabel class="label-xs truncate">{{ group.project.name }}</DropdownMenuLabel>
                        <DropdownMenuItem
                            v-for="e in group.providers"
                            :key="e.slug"
                            @select="copy(e.project, project.ref, e.slug)"
                        >
                            <span class="min-w-0 flex-1 truncate">{{ e.name }}</span>
                            <span class="font-mono text-[11px] text-muted-foreground">{{ e.slug }}</span>
                        </DropdownMenuItem>
                    </template>
                </DropdownMenuContent>
            </DropdownMenu>
        </div>

        <form novalidate class="flex flex-col gap-3 border-t pt-4" @submit.prevent="saveRedirects">
            <Field
                label="Redirect URLs"
                for="oauth-redirects"
                :error="error"
                hint="One per line. After sign-in, users go back only to these URLs or paths below them."
            >
                <Textarea
                    id="oauth-redirects"
                    v-model="redirectUrls"
                    rows="3"
                    class="font-mono text-xs"
                    placeholder="https://app.example.com/auth/callback"
                />
            </Field>
            <label class="flex items-center justify-between gap-3 text-xs text-muted-foreground">
                Also allow http://localhost during development
                <Switch v-model="allowLocalhost" aria-label="Allow localhost redirects" />
            </label>
            <Button type="submit" variant="outline" size="sm" class="self-end" :disabled="saving">
                <Loader2 v-if="saving" class="animate-spin" />
                Save redirect URLs
            </Button>
        </form>

        <OAuthProviderDialog
            v-model:open="dialogOpen"
            :provider="editing"
            :callback-url="callbackUrl"
            @saved="reload"
        />
    </section>
</template>
