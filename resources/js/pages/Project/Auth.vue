<script setup lang="ts">
import { Users } from '@lucide/vue';
import { computed } from 'vue';
import CodeBlock from '@/components/CodeBlock.vue';
import PageHeader from '@/components/PageHeader.vue';
import OAuthProvidersCard from '@/components/project/OAuthProvidersCard.vue';
import { Button } from '@/components/ui/button';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import ProjectLayout from '@/layouts/ProjectLayout.vue';
import { pluralize } from '@/lib/format';
import type { AuthRedirects, OAuthProvider, OAuthProviderElsewhere, Project } from '@/types';

const props = defineProps<{
    project: Project;
    /** How many users the project has, and the table that lists them. */
    users: number;
    users_table: string;
    providers: OAuthProvider[];
    providers_elsewhere: OAuthProviderElsewhere[];
    callback_url: string;
    redirects: AuthRedirects;
}>();

const endpoints = [
    { method: 'POST', path: 'signup' },
    { method: 'POST', path: 'token' },
    { method: 'POST', path: 'token?grant_type=refresh_token' },
    { method: 'POST', path: 'logout' },
    { method: 'GET', path: 'user' },
    { method: 'GET', path: 'authorize?provider=' },
];

const base = computed(() => `${props.project.api_url}/auth/v1/${props.project.ref}`);
const jsSnippet = `// Sign up and sign in; the session is kept in localStorage and refreshed automatically
await tp.auth.signUp({ email, password, options: { data: { name: 'Ada' } } }) // data fills users columns
const { data, error } = await tp.auth.signInWithPassword({ email, password })

// Every later request carries the user's JWT
const { data: { user } } = await tp.auth.getUser() // user.name, user.avatar_url, ...
await tp.auth.updateUser({ data: { name: 'Ada Lovelace' } })

tp.auth.onAuthStateChange((event, session) => console.log(event, session?.user.email))
await tp.auth.signOut()`;
const curlSnippet = computed(
    () => `curl -X POST '${base.value}/token' \\
  -H "Authorization: Bearer ${props.project.anon_key || 'tp_anon_...'}" \\
  -H "Content-Type: application/json" \\
  -d '{"email":"ada@example.com","password":"correct horse"}'`,
);
</script>

<template>
    <ProjectLayout title="Authentication">
        <PageHeader title="Authentication" description="How people sign in to your app. The users themselves are rows in the table editor.">
            <Button variant="outline" as-child>
                <Link :href="`/project/${project.ref}/editor/${users_table}`"><Users /> {{ pluralize(users, 'user') }}</Link>
            </Button>
        </PageHeader>

        <div class="grid items-start gap-6 lg:grid-cols-2">
            <OAuthProvidersCard
                :project="project"
                :providers="providers"
                :elsewhere="providers_elsewhere"
                :callback-url="callback_url"
                :redirects="redirects"
            />
            <aside class="flex min-w-0 flex-col gap-4 rounded-lg border bg-card p-4">
                <div>
                    <h2 class="text-sm font-medium">Auth endpoints</h2>
                    <p class="mt-1 text-xs text-muted-foreground">
                        Email and password auth. Access tokens are HS256 JWTs valid for an hour; the refresh token keeps a session going until it goes unused
                        for 30 days.
                    </p>
                </div>
                <ul class="flex flex-col gap-1.5 font-mono text-xs">
                    <li v-for="e in endpoints" :key="e.path" class="grid grid-cols-[2.5rem_minmax(0,1fr)] gap-2">
                        <span :class="e.method === 'GET' ? 'text-info' : 'text-brand-text'">{{ e.method }}</span>
                        <span class="truncate" :title="`/auth/v1/${project.ref}/${e.path}`"
                            >/auth/v1/{{ project.ref }}/{{ e.path }}</span
                        >
                    </li>
                </ul>
                <Tabs default-value="js">
                    <TabsList>
                        <TabsTrigger value="js">JS client</TabsTrigger>
                        <TabsTrigger value="curl">curl</TabsTrigger>
                    </TabsList>
                    <TabsContent value="js" class="mt-3"><CodeBlock :code="jsSnippet" language="typescript" bare /></TabsContent>
                    <TabsContent value="curl" class="mt-3"><CodeBlock :code="curlSnippet" language="bash" bare /></TabsContent>
                </Tabs>
                <Link href="/docs/auth" class="text-xs text-brand-text hover:underline">Auth guide →</Link>
            </aside>
        </div>
    </ProjectLayout>
</template>
