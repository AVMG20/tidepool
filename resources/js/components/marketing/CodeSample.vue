<script setup lang="ts">
import { ArrowUpRight } from '@lucide/vue';
import { computed, ref } from 'vue';
import FrameworkIcon from '@/components/marketing/FrameworkIcon.vue';
import { highlight } from '@/lib/highlight';
import { cn } from '@/lib/utils';

// Kept out of the literal so the SFC parser doesn't end this block early.
const END = '<' + '/script>';

type Name = 'react' | 'next' | 'vue' | 'svelte' | 'js' | 'node' | 'go';

const samples: { name: Name; label: string; language: string; doc: string; code: string }[] = [
    {
        name: 'react',
        label: 'React',
        language: 'typescript',
        doc: '/docs/js-client',
        code: `import { createClient } from '@tidepool/js'

const tp = createClient(
  import.meta.env.VITE_TIDEPOOL_URL,
  import.meta.env.VITE_TIDEPOOL_REF,
  import.meta.env.VITE_TIDEPOOL_ANON_KEY
)

export default function App() {
  const [todos, setTodos] = useState([])

  useEffect(() => {
    tp.from('todos').select('*')
      .then(({ data }) => setTodos(data ?? []))
  }, [])

  return <TodoList items={todos} />
}`,
    },
    {
        name: 'next',
        label: 'Next.js',
        language: 'typescript',
        doc: '/docs/js-client',
        code: `import { createClient } from '@tidepool/js'

const tp = createClient(
  process.env.TIDEPOOL_URL!,
  process.env.TIDEPOOL_REF!,
  process.env.TIDEPOOL_SERVICE_KEY!
)

export default async function Page() {
  const { data: posts } = await tp
    .from('posts')
    .select('id,title,published_at')
    .eq('public', true)
    .order('published_at', { ascending: false })
    .limit(20)

  return <PostList posts={posts ?? []} />
}`,
    },
    {
        name: 'vue',
        label: 'Vue',
        language: 'typescript',
        doc: '/docs/js-client',
        code: `<script setup lang="ts">
import { createClient } from '@tidepool/js'

const tp = createClient(TIDEPOOL_URL, TIDEPOOL_REF, TIDEPOOL_ANON_KEY)
const messages = ref([])

const { data } = await tp.from('messages').select('*').limit(50)
messages.value = data ?? []

tp.channel('chat')
  .on('change', { table: 'messages', event: 'INSERT' },
    (c) => messages.value.push(c.record))
  .subscribe()
${END}`,
    },
    {
        name: 'svelte',
        label: 'Svelte',
        language: 'typescript',
        doc: '/docs/js-client',
        code: `<script lang="ts">
  import { createClient } from '@tidepool/js'

  const tp = createClient(TIDEPOOL_URL, TIDEPOOL_REF, TIDEPOOL_ANON_KEY)
  let email = $state('')
  let password = $state('')

  async function signIn() {
    const { error } = await tp.auth.signInWithPassword({ email, password })
    if (error) alert(error.message)
  }
${END}

<form onsubmit={signIn}>…</form>`,
    },
    {
        name: 'js',
        label: 'JavaScript',
        language: 'html',
        doc: '/docs/js-client',
        code: `<script type="module">
  // Every Tidepool install serves the client itself
  import { createClient } from 'https://your-tidepool.example.com/sdk/tidepool.js'

  const tp = createClient(
    'https://your-tidepool.example.com',
    'abcdefghijklmnopqrst',
    'tp_anon_...'
  )

  const { data } = tp.storage
    .from('avatars')
    .getPublicUrl('me.png', { transform: { width: 256, format: 'webp' } })

  document.querySelector('img').src = data.publicUrl
${END}`,
    },
    {
        name: 'node',
        label: 'Node',
        language: 'typescript',
        doc: '/docs/js-client',
        code: `import { createClient } from '@tidepool/js'

const tp = createClient(TIDEPOOL_URL, TIDEPOOL_REF, process.env.TIDEPOOL_SERVICE_KEY)

const embedding = await embed('how do I reset my password?')

const { data: matches } = await tp
  .from('docs')
  .nearest('embedding', embedding, { k: 5, metric: 'cosine' })

for (const doc of matches ?? []) {
  console.log(doc._distance.toFixed(3), doc.title)
}`,
    },
    {
        name: 'go',
        label: 'Go function',
        language: 'go',
        doc: '/docs/functions',
        code: `package main

import "tidepool"

// Runs before every insert into comments.
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	post, err := ctx.DB.First(
		"SELECT public FROM posts WHERE id = ?", w.New["post_id"])
	if err != nil || post == nil || post["public"] != int64(1) {
		return tidepool.Reject(422, "comments need a public post")
	}
	w.New["author_id"] = ctx.User.ID
	return nil
}`,
    },
];

const active = ref<Name>('react');
const current = computed(() => samples.find((s) => s.name === active.value)!);
const html = computed(() => highlight(current.value.code, current.value.language));

function onKey(e: KeyboardEvent, i: number) {
    const dir = e.key === 'ArrowRight' ? 1 : e.key === 'ArrowLeft' ? -1 : 0;
    if (!dir) return;
    e.preventDefault();
    const next = samples[(i + dir + samples.length) % samples.length]!;
    active.value = next.name;
    (document.getElementById(`sample-tab-${next.name}`) as HTMLElement | null)?.focus();
}
</script>

<template>
    <div class="overflow-hidden rounded-xl border bg-surface">
        <div role="tablist" aria-label="Framework" class="grid grid-cols-7 border-b">
            <button
                v-for="(s, i) in samples"
                :id="`sample-tab-${s.name}`"
                :key="s.name"
                type="button"
                role="tab"
                :aria-selected="active === s.name"
                :aria-controls="`sample-panel`"
                :tabindex="active === s.name ? 0 : -1"
                :title="s.label"
                :class="
                    cn(
                        'flex h-14 items-center justify-center border-r text-subtle-foreground transition-colors last:border-r-0 hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:ring-inset sm:h-16',
                        active === s.name && 'bg-surface-2 text-foreground',
                    )
                "
                @click="active = s.name"
                @keydown="onKey($event, i)"
            >
                <FrameworkIcon :name="s.name" />
                <span class="sr-only">{{ s.label }}</span>
            </button>
        </div>
        <div id="sample-panel" role="tabpanel" :aria-labelledby="`sample-tab-${active}`" class="relative">
            <pre class="h-[27rem] overflow-auto p-5 pb-20 font-mono text-[12.5px] leading-[1.7] sm:p-8 sm:pb-20 sm:text-[13px]"><code class="hljs" v-html="html" /></pre>
            <Link
                :href="current.doc"
                class="absolute right-5 bottom-5 inline-flex items-center gap-1.5 rounded-full border border-border-strong bg-surface/90 px-4 py-1.5 text-sm text-muted-foreground backdrop-blur transition-colors hover:text-foreground"
            >
                Read docs for {{ current.label }} <ArrowUpRight class="size-4" />
            </Link>
        </div>
    </div>
</template>
