<script setup lang="ts">
import { ref } from 'vue';
import { highlight } from '@/lib/highlight';
import { cn } from '@/lib/utils';

interface Snippet {
    title: string;
    code: string;
    language: string;
}

const js = (code: string): Snippet => ({ title: 'app.js', code, language: 'typescript' });
const json = (title: string, code: string): Snippet => ({ title, code, language: 'json' });

const parts = [
    {
        name: 'Database',
        href: '/docs/rest',
        text: 'Each project is its own Turso file, with writes that run concurrently. Every table gets a REST API that follows your foreign keys.',
        snippets: [
            js(`const { data } = await tp
  .from('posts')
  .select('title, comments(body)')
  .eq('public', true)`),
            json(
                'data',
                `[
  { "title": "Low tide at seven",
    "comments": [{ "body": "Bring boots" }] },
  { "title": "What lives in a pool", "comments": [] }
]`,
            ),
        ],
    },
    {
        name: 'Vector search',
        href: '/docs/rest#vector-search',
        text: 'Embeddings are a column type, so they sit in the row they describe.',
        snippets: [
            js(`const { data } = await tp
  .from('posts')
  .nearest('embedding', vector, { k: 2 })
  .select('id,title')`),
            json(
                'data, closest first',
                `[
  { "id": 4, "title": "What lives in a pool", "_distance": 0.08 },
  { "id": 1, "title": "Low tide at seven", "_distance": 0.31 }
]`,
            ),
        ],
    },
    {
        name: 'Auth',
        href: '/docs/auth',
        text: 'Passwords or OAuth. Give a table an owner column and people only see their own rows.',
        snippets: [
            js(`await tp.auth.signUp({
  email: 'ada@example.com',
  password: 'correct horse',
})

// from here on, requests are Ada's
const { data } = await tp.from('notes').select()`),
            json('data, only her rows', `[{ "id": 12, "body": "Buy waders", "user_id": "9f1c…" }]`),
        ],
    },
    {
        name: 'Storage',
        href: '/docs/storage',
        text: 'Public and private buckets. Ask for an image at any size and the result is cached.',
        snippets: [
            js(`const { data } = tp.storage
  .from('avatars')
  .getPublicUrl('me.png', {
    transform: { width: 256, format: 'webp' },
  })`),
            json(
                'data',
                `{
  "publicUrl": "https://…/render/avatars/me.png?width=256&format=webp"
}`,
            ),
        ],
    },
    {
        name: 'Realtime',
        href: '/docs/realtime',
        text: 'Row changes, broadcast and presence share one WebSocket.',
        snippets: [
            js(`tp.channel('chat')
  .on('change', { table: 'messages', event: '*' }, render)
  .subscribe()`),
            json(
                'what render gets',
                `{
  "table": "messages",
  "type": "INSERT",
  "record": { "id": 88, "body": "Tide's out!" },
  "source": "rest"
}`,
            ),
        ],
    },
    {
        name: 'Go functions',
        href: '/docs/functions',
        text: 'Endpoints, table hooks, queued jobs and cron. Saving one deploys it.',
        snippets: [
            js(`const { data } = await tp.functions.invoke('greet', {
  body: { name: 'Ada' },
})`),
            {
                title: 'greet, in Go',
                language: 'go',
                code: `func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {
	var in struct{ Name string \`json:"name"\` }
	if err := req.JSON(&in); err != nil {
		return nil, err
	}
	return map[string]any{"message": "Hello, " + in.Name}, nil
}`,
            },
        ],
    },
];

const open = ref(0);
</script>

<template>
    <!-- One list: on wide screens the open part's code moves to the right-hand side.
         Animate only inside it: an animated ancestor would become what the panel is positioned against. -->
    <ul class="relative lg:min-h-[37rem]">
        <li v-for="(p, i) in parts" :key="p.name" class="border-b lg:w-[38%] lg:border-0">
            <h3>
                <button
                    type="button"
                    :aria-expanded="open === i"
                    :class="
                        cn(
                            'w-full cursor-pointer rounded-md py-4 text-left text-3xl font-semibold tracking-tight text-muted-foreground transition-colors outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50 sm:text-4xl lg:py-3 xl:text-5xl',
                            open === i && 'text-foreground',
                        )
                    "
                    @click="open = i"
                >
                    {{ p.name }}
                </button>
            </h3>
            <div v-if="open === i" class="pb-6 lg:pb-5">
                <p class="max-w-md animate-in duration-300 fade-in motion-reduce:animate-none leading-7 text-muted-foreground">
                    {{ p.text }}
                    <Link :href="p.href" class="text-link whitespace-nowrap">Read the docs</Link>
                </p>
                <div
                    class="deep dark mt-6 flex flex-col rounded-2xl bg-background text-foreground lg:absolute lg:inset-y-0 lg:right-0 lg:mt-0 lg:w-[57%]"
                >
                    <figure
                        v-for="s in p.snippets"
                        :key="s.title"
                        class="flex animate-in duration-300 fade-in motion-reduce:animate-none flex-col p-5 not-first:border-t sm:p-8 lg:flex-1 lg:p-10"
                    >
                        <figcaption class="font-mono text-xs text-muted-foreground">{{ s.title }}</figcaption>
                        <pre
                            class="mt-4 overflow-x-auto font-mono text-[13px] leading-6 [tab-size:3] xl:text-[15px] xl:leading-7"
                            tabindex="0"
                        ><code class="hljs" v-html="highlight(s.code, s.language)" /></pre>
                    </figure>
                </div>
            </div>
        </li>
    </ul>
</template>
