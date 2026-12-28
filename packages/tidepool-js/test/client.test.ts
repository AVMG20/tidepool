import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createClient, type Change } from '../src/index';

interface Call {
    url: string;
    method: string;
    headers: Record<string, string>;
    body: unknown;
}

function json(body: unknown, status = 200, headers: Record<string, string> = {}): Response {
    return new Response(body === null ? null : JSON.stringify(body), {
        status,
        headers: { 'content-type': 'application/json', ...headers },
    });
}

/** A fetch stub that records calls and answers with the queued responses (default `[]`). */
function mockFetch(...responses: (Response | (() => Response) | Error)[]) {
    const calls: Call[] = [];
    const fn = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const headers = (init?.headers ?? {}) as Record<string, string>;
        let body: unknown = init?.body ?? undefined;
        if (typeof body === 'string' && headers['Content-Type'] === 'application/json') body = JSON.parse(body);
        calls.push({ url: String(input), method: init?.method ?? 'GET', headers, body });
        const next = responses.shift();
        if (next instanceof Error) throw next;
        if (typeof next === 'function') return next();
        return next ?? json([]);
    });
    return { fetch: fn as unknown as typeof fetch, calls };
}

const URL_ = 'https://tp.example.com';
const REF = 'abcdefghijklmnopqrst';
const KEY = 'tp_anon_test';

function client(...responses: Parameters<typeof mockFetch>) {
    const m = mockFetch(...responses);
    const tp = createClient(URL_, REF, KEY, { fetch: m.fetch, auth: { persistSession: false } });
    return { tp, calls: m.calls };
}

function query(url: string): URLSearchParams {
    return new URL(url).searchParams;
}

describe('query builder', () => {
    it('builds select, filters, order and limit', async () => {
        const { tp, calls } = client(json([{ id: 1 }]));
        const { data, error } = await tp
            .from('todos')
            .select('id, title')
            .eq('done', false)
            .gt('priority', 2)
            .ilike('title', '%ship%')
            .is('deleted_at', null)
            .order('created_at', { ascending: false })
            .order('id')
            .limit(20);

        expect(error).toBeNull();
        expect(data).toEqual([{ id: 1 }]);
        const call = calls[0]!;
        expect(call.method).toBe('GET');
        expect(call.url.startsWith(`${URL_}/rest/v1/${REF}/todos?`)).toBe(true);
        expect(call.headers.Authorization).toBe(`Bearer ${KEY}`);
        const q = query(call.url);
        expect(q.get('select')).toBe('id,title');
        expect(q.get('done')).toBe('eq.false');
        expect(q.get('priority')).toBe('gt.2');
        expect(q.get('title')).toBe('ilike.%ship%');
        expect(q.get('deleted_at')).toBe('is.null');
        expect(q.get('order')).toBe('created_at.desc,id');
        expect(q.get('limit')).toBe('20');
    });

    it('filters, sorts and limits related rows', async () => {
        const { tp, calls } = client();
        await tp
            .from('posts')
            .select('id, comments!inner(id, author:users(name))')
            .eq('comments.approved', true)
            .order('id')
            .order('pinned', { ascending: false, referencedTable: 'comments' })
            .order('id', { referencedTable: 'comments' })
            .limit(5)
            .limit(3, { referencedTable: 'comments' });
        const q = query(calls[0]!.url);
        expect(q.get('select')).toBe('id,comments!inner(id,author:users(name))');
        expect(q.get('comments.approved')).toBe('eq.true');
        expect(q.get('order')).toBe('id');
        expect(q.get('comments.order')).toBe('pinned.desc,id');
        expect(q.get('limit')).toBe('5');
        expect(q.get('comments.limit')).toBe('3');
    });

    it('serializes in() and not() lists, quoting values with commas', async () => {
        const { tp, calls } = client();
        await tp
            .from('t')
            .select()
            .in('id', [1, 2, 3])
            .in('tag', ['a,b', 'c'])
            .not('status', 'in', ['draft', 'archived'])
            .not('owner', 'is', null)
            .neq('n', 0);
        const q = query(calls[0]!.url);
        expect(q.get('id')).toBe('in.(1,2,3)');
        expect(q.get('tag')).toBe('in.("a,b",c)');
        expect(q.get('status')).toBe('not.in.(draft,archived)');
        expect(q.get('owner')).toBe('not.is.null');
        expect(q.get('n')).toBe('neq.0');
        expect(q.has('select')).toBe(false);
    });

    it('keeps several filters on the same column', async () => {
        const { tp, calls } = client();
        await tp.from('t').select().gte('age', 18).lt('age', 65);
        expect(query(calls[0]!.url).getAll('age')).toEqual(['gte.18', 'lt.65']);
    });

    it('turns range() into offset and limit', async () => {
        const { tp, calls } = client();
        await tp.from('t').select().range(20, 29);
        const q = query(calls[0]!.url);
        expect(q.get('offset')).toBe('20');
        expect(q.get('limit')).toBe('10');
    });

    it('asks for and reads an exact count', async () => {
        const { tp, calls } = client(json([{ id: 1 }], 200, { 'x-total-count': '42' }));
        const res = await tp.from('t').select('*', { count: 'exact' }).limit(1);
        expect(res.count).toBe(42);
        expect(query(calls[0]!.url).get('count')).toBe('exact');
        expect(calls[0]!.headers.Prefer).toBe('count=exact');
    });

    it('head: true returns only the count', async () => {
        const { tp } = client(json([{ id: 1 }], 200, { 'x-total-count': '7' }));
        const res = await tp.from('t').select('*', { count: 'exact', head: true });
        expect(res.data).toBeNull();
        expect(res.count).toBe(7);
    });

    it('single() resolves to one row or an error', async () => {
        const { tp, calls } = client(json([{ id: 1 }]), json([]), json([{ id: 1 }, { id: 2 }]));
        const one = await tp.from('t').select().eq('id', 1).single();
        expect(one.data).toEqual({ id: 1 });
        expect(query(calls[0]!.url).get('limit')).toBe('2');

        const none = await tp.from('t').select().eq('id', 9).single();
        expect(none.data).toBeNull();
        expect(none.error?.code).toBe('not_found');

        const many = await tp.from('t').select().single();
        expect(many.error?.code).toBe('multiple_rows');
    });

    it('maybeSingle() resolves to null when nothing matches', async () => {
        const { tp } = client(json([]));
        const res = await tp.from('t').select().eq('id', 9).maybeSingle();
        expect(res.error).toBeNull();
        expect(res.data).toBeNull();
    });

    it('insert posts the rows and resolves to the stored rows', async () => {
        const { tp, calls } = client(json([{ id: 5, title: 'Ship it' }], 201));
        const { data, status } = await tp.from('todos').insert({ title: 'Ship it' }).select();
        expect(status).toBe(201);
        expect(data).toEqual([{ id: 5, title: 'Ship it' }]);
        expect(calls[0]!.method).toBe('POST');
        expect(calls[0]!.body).toEqual({ title: 'Ship it' });
        expect(calls[0]!.url).toBe(`${URL_}/rest/v1/${REF}/todos`);
    });

    it('update sends PATCH with filters', async () => {
        const { tp, calls } = client(json([{ id: 1, done: true }]));
        await tp.from('todos').update({ done: true }).eq('id', 1);
        expect(calls[0]!.method).toBe('PATCH');
        expect(calls[0]!.body).toEqual({ done: true });
        expect(query(calls[0]!.url).get('id')).toBe('eq.1');
    });

    it('delete sends DELETE with filters', async () => {
        const { tp, calls } = client(json([{ id: 1 }, { id: 2 }]));
        const { data } = await tp.from('todos').delete().in('id', [1, 2]);
        expect(calls[0]!.method).toBe('DELETE');
        expect(calls[0]!.body).toBeUndefined();
        expect(query(calls[0]!.url).get('id')).toBe('in.(1,2)');
        expect(data).toHaveLength(2);
    });

    it('nearest posts the vector and puts select in the body', async () => {
        const { tp, calls } = client(json([{ id: 1, _distance: 0.1 }]));
        const { data } = await tp
            .from('docs')
            .nearest('embedding', new Float32Array([0.5, 0.25]), { k: 3, metric: 'l2' })
            .select('id,title')
            .eq('lang', 'en');
        expect(data?.[0]?._distance).toBe(0.1);
        const call = calls[0]!;
        expect(call.method).toBe('POST');
        expect(call.url.split('?')[0]).toBe(`${URL_}/rest/v1/${REF}/docs/nearest`);
        expect(call.body).toEqual({ column: 'embedding', vector: [0.5, 0.25], k: 3, metric: 'l2', select: 'id,title' });
        const q = query(call.url);
        expect(q.get('lang')).toBe('eq.en');
        expect(q.has('select')).toBe(false);
    });

    it('is a real thenable', async () => {
        const { tp } = client(json([{ id: 1 }]));
        const ids = await tp
            .from('t')
            .select()
            .then((r) => r.data?.map((row) => row.id));
        expect(ids).toEqual([1]);
    });
});

describe('errors', () => {
    it('maps the error envelope to { data: null, error }', async () => {
        const { tp } = client(json({ error: { code: 'forbidden', message: 'this key lacks data:write' } }, 403));
        const res = await tp.from('t').insert({ a: 1 });
        expect(res.data).toBeNull();
        expect(res.status).toBe(403);
        expect(res.error).toMatchObject({ code: 'forbidden', message: 'this key lacks data:write', status: 403 });
    });

    it('turns a rejected hook into an error with its status', async () => {
        const { tp } = client(json({ error: { code: 'rejected', message: 'comments need a public post' } }, 422));
        const res = await tp.from('comments').insert({ post_id: 1 });
        expect(res.error?.code).toBe('rejected');
        expect(res.error?.status).toBe(422);
    });

    it('exposes validation messages per field', async () => {
        const fields = { email: ['The email field must be a valid email address.'] };
        const { tp } = client(
            json({ error: { code: 'validation_failed', message: fields.email[0], fields, row: 0 } }, 422),
        );
        const res = await tp.from('users').insert({ email: 'nope' });
        expect(res.error).toMatchObject({ code: 'validation_failed', status: 422, fields });
    });

    it('reports network failures without throwing', async () => {
        const { tp } = client(new TypeError('Failed to fetch'));
        const res = await tp.from('t').select();
        expect(res.data).toBeNull();
        expect(res.error?.code).toBe('network_error');
        expect(res.error?.status).toBe(0);
    });

    it('keeps plain-text error bodies', async () => {
        const { tp } = client(new Response('upstream exploded', { status: 502 }));
        const res = await tp.from('t').select();
        expect(res.error).toMatchObject({ code: 'server_error', message: 'upstream exploded', status: 502 });
    });
});

describe('sql', () => {
    it('returns the results array', async () => {
        const result = { statement: 'select 1', columns: ['1'], rows: [[1]], rows_affected: 0, last_insert_id: 0, duration_ms: 0.2 };
        const { tp, calls } = client(json({ results: [result] }));
        const { data } = await tp.sql('select 1');
        expect(data).toEqual([result]);
        expect(calls[0]!.url).toBe(`${URL_}/api/v1/projects/${REF}/sql`);
        expect(calls[0]!.body).toEqual({ query: 'select 1' });
    });

    it('exposes statement_index and the partial results', async () => {
        const { tp } = client(
            json({ error: { code: 'sql_error', message: 'no such table: nope', statement_index: 1 }, results: [{ statement: 'select 1' }] }, 400),
        );
        const { error } = await tp.sql('select 1; select * from nope');
        expect(error?.statement_index).toBe(1);
        expect(error?.details).toEqual({ results: [{ statement: 'select 1' }] });
    });
});

describe('auth', () => {
    const session = { access_token: 'h.eyJleHAiOjk5OTk5OTk5OTl9.s', token_type: 'bearer', expires_in: 3600, user: { id: 'u1', email: 'a@b.c' } };

    it('signs in, then uses the user token for requests', async () => {
        const { tp, calls } = client(json(session), json([]));
        const events: string[] = [];
        tp.auth.onAuthStateChange((e) => events.push(e));
        const { data, error } = await tp.auth.signInWithPassword({ email: 'a@b.c', password: 'secret12' });
        expect(error).toBeNull();
        expect(data?.user.id).toBe('u1');
        expect(calls[0]!.url).toBe(`${URL_}/auth/v1/${REF}/token`);
        expect(calls[0]!.body).toEqual({ email: 'a@b.c', password: 'secret12' });

        await tp.from('t').select();
        expect(calls[1]!.headers.Authorization).toBe(`Bearer ${session.access_token}`);

        const s = await tp.auth.getSession();
        expect(s.data.session?.user.email).toBe('a@b.c');

        await tp.auth.signOut();
        expect((await tp.auth.getSession()).data.session).toBeNull();
        await Promise.resolve();
        expect(events).toContain('SIGNED_IN');
        expect(events).toContain('SIGNED_OUT');
    });

    it('signUp stores the returned session', async () => {
        const { tp, calls } = client(json(session, 201));
        const { data } = await tp.auth.signUp({ email: 'a@b.c', password: 'secret12', options: { data: { name: 'A' } } });
        expect(data?.session?.access_token).toBe(session.access_token);
        expect(calls[0]!.body).toEqual({ email: 'a@b.c', password: 'secret12', data: { name: 'A' } });
    });

    it('persists the session in the given storage', async () => {
        const store = new Map<string, string>();
        const storage = { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => void store.set(k, v), removeItem: (k: string) => void store.delete(k) };
        const m = mockFetch(json(session));
        const tp = createClient(URL_, REF, KEY, { fetch: m.fetch, auth: { storage } });
        await tp.auth.signInWithPassword({ email: 'a@b.c', password: 'x' });
        expect(store.has(`tidepool.auth.${REF}`)).toBe(true);

        const again = createClient(URL_, REF, KEY, { fetch: m.fetch, auth: { storage } });
        expect((await again.auth.getSession()).data.session?.user.id).toBe('u1');
    });

    it('getUser reads a users table column named user as a column', async () => {
        const { tp } = client(json(tokenResponse('r1')), json({ ...user, user: 'alice' }));
        await tp.auth.signInWithPassword({ email: 'a@b.c', password: 'x' });
        const { data } = await tp.auth.getUser();
        expect(data?.user).toMatchObject({ id: 'u1', user: 'alice' });
        expect((await tp.auth.getSession()).data.session?.user.id).toBe('u1');
    });

    it('getUser without a session is an error', async () => {
        const { tp } = client();
        const res = await tp.auth.getUser();
        expect(res.error?.code).toBe('no_session');
    });
});

/** A JWT-shaped token that expires `seconds` from now. */
function jwt(seconds: number, sub = 'u1'): string {
    const payload = btoa(JSON.stringify({ sub, exp: Math.floor(Date.now() / 1000) + seconds })).replace(/=+$/, '');
    return `h.${payload}.s${Math.random().toString(36).slice(2, 8)}`;
}

function memoryStorage() {
    const store = new Map<string, string>();
    return {
        store,
        storage: {
            getItem: (k: string) => store.get(k) ?? null,
            setItem: (k: string, v: string) => void store.set(k, v),
            removeItem: (k: string) => void store.delete(k),
        },
    };
}

const user = { id: 'u1', email: 'a@b.c' };
const tokenResponse = (refresh: string, access = jwt(3600)) => ({ access_token: access, refresh_token: refresh, token_type: 'bearer', expires_in: 3600, user });
const KEY_AUTH = `Bearer ${KEY}`;

describe('sessions', () => {
    beforeEach(() => {
        vi.useFakeTimers();
    });
    afterEach(() => {
        vi.useRealTimers();
    });

    it('refreshes shortly before the access token expires', async () => {
        const first = tokenResponse('r1');
        const second = tokenResponse('r2');
        const { tp, calls } = client(json(first), json(second), json([]));
        const events: string[] = [];
        tp.auth.onAuthStateChange((e) => events.push(e));
        await tp.auth.signInWithPassword({ email: 'a@b.c', password: 'x' });
        expect(calls[0]!.headers.Authorization).toBe(KEY_AUTH);

        await vi.advanceTimersByTimeAsync((3600 - 120) * 1000);
        expect(calls).toHaveLength(1);
        await vi.advanceTimersByTimeAsync(61 * 1000);
        expect(calls).toHaveLength(2);
        expect(calls[1]!.url).toBe(`${URL_}/auth/v1/${REF}/token?grant_type=refresh_token`);
        expect(calls[1]!.headers.Authorization).toBe(KEY_AUTH);
        expect(calls[1]!.body).toEqual({ refresh_token: 'r1' });
        expect(events).toContain('TOKEN_REFRESHED');
        expect(events).not.toContain('SIGNED_OUT');

        await tp.from('t').select();
        expect(calls[2]!.headers.Authorization).toBe(`Bearer ${second.access_token}`);
        expect((await tp.auth.getSession()).data.session?.refresh_token).toBe('r2');
    });

    it('refreshes an expired session on load before the first request', async () => {
        const { store, storage } = memoryStorage();
        store.set(`tidepool.auth.${REF}`, JSON.stringify({ ...tokenResponse('r1', jwt(-10)), expires_at: Math.floor(Date.now() / 1000) - 10 }));
        const fresh = tokenResponse('r2');
        const m = mockFetch(json(fresh), json([{ id: 1 }]));
        const tp = createClient(URL_, REF, KEY, { fetch: m.fetch, auth: { storage } });

        const initial: (string | undefined)[] = [];
        tp.auth.onAuthStateChange((e, s) => e === 'INITIAL_SESSION' && initial.push(s?.refresh_token));
        const { data } = await tp.auth.getSession();
        expect(data.session?.access_token).toBe(fresh.access_token);
        expect(m.calls[0]!.body).toEqual({ refresh_token: 'r1' });

        await tp.from('t').select();
        expect(m.calls).toHaveLength(2);
        expect(m.calls[1]!.headers.Authorization).toBe(`Bearer ${fresh.access_token}`);
        expect(initial).toEqual(['r2']);
        expect(JSON.parse(store.get(`tidepool.auth.${REF}`)!).refresh_token).toBe('r2');
    });

    it('refreshes once after a 401 and retries the request', async () => {
        const fresh = tokenResponse('r2');
        const { tp, calls } = client(
            json(tokenResponse('r1')),
            json({ error: { code: 'unauthorized', message: 'jwt expired' } }, 401),
            json(fresh),
            json([{ id: 1 }]),
            json({ error: { code: 'unauthorized', message: 'nope' } }, 401),
            json(tokenResponse('r3')),
            json({ error: { code: 'unauthorized', message: 'still nope' } }, 401),
        );
        await tp.auth.signInWithPassword({ email: 'a@b.c', password: 'x' });

        const { data, error } = await tp.from('t').select();
        expect(error).toBeNull();
        expect(data).toEqual([{ id: 1 }]);
        expect(calls[2]!.url).toContain('grant_type=refresh_token');
        expect(calls[3]!.headers.Authorization).toBe(`Bearer ${fresh.access_token}`);

        const again = await tp.from('t').select();
        expect(again.error?.status).toBe(401);
        expect(calls).toHaveLength(7);
    });

    it('shares one refresh between concurrent requests', async () => {
        const { tp, calls } = client(json({ ...tokenResponse('r1'), expires_in: 30 }), json(tokenResponse('r2')), json([]), json([]));
        await tp.auth.signInWithPassword({ email: 'a@b.c', password: 'x' });
        await Promise.all([tp.from('a').select(), tp.from('b').select()]);
        expect(calls.filter((c) => c.url.includes('grant_type=refresh_token'))).toHaveLength(1);
        expect(calls).toHaveLength(4);
    });

    it('signs out only when the refresh is refused', async () => {
        const { tp } = client(
            json(tokenResponse('r1')),
            new Error('offline'),
            json({ error: { code: 'invalid_grant', message: 'the session has ended' } }, 400),
        );
        const events: string[] = [];
        tp.auth.onAuthStateChange((e) => events.push(e));
        await tp.auth.signInWithPassword({ email: 'a@b.c', password: 'x' });

        const offline = await tp.auth.refreshSession();
        expect(offline.error?.code).toBe('network_error');
        expect((await tp.auth.getSession()).data.session?.refresh_token).toBe('r1');
        expect(events).not.toContain('SIGNED_OUT');

        const refused = await tp.auth.refreshSession();
        expect(refused.error?.code).toBe('invalid_grant');
        expect((await tp.auth.getSession()).data.session).toBeNull();
        expect(events.slice(-2)).toEqual(['TOKEN_EXPIRED', 'SIGNED_OUT']);
    });

    it('signOut ends the session on the server', async () => {
        const { tp, calls } = client(json(tokenResponse('r1')), json(null, 204), json(tokenResponse('r2')), json({ error: { code: 'invalid_grant', message: 'gone' } }, 400));
        await tp.auth.signInWithPassword({ email: 'a@b.c', password: 'x' });
        expect((await tp.auth.signOut()).error).toBeNull();
        expect(calls[1]!.url).toBe(`${URL_}/auth/v1/${REF}/logout`);
        expect(calls[1]!.headers.Authorization).toBe(KEY_AUTH);
        expect(calls[1]!.body).toEqual({ refresh_token: 'r1' });
        expect((await tp.auth.getSession()).data.session).toBeNull();

        await tp.auth.signInWithPassword({ email: 'a@b.c', password: 'x' });
        expect((await tp.auth.signOut({ scope: 'global' })).error).toBeNull();
        expect(calls[3]!.url).toBe(`${URL_}/auth/v1/${REF}/logout?scope=global`);
        expect((await tp.auth.getSession()).data.session).toBeNull();
    });

    it('updateUser changes the password and keeps this device signed in', async () => {
        const fresh = tokenResponse('r2');
        const { tp, calls } = client(json(tokenResponse('r1')), json(fresh));
        const events: string[] = [];
        tp.auth.onAuthStateChange((e) => events.push(e));
        await tp.auth.signInWithPassword({ email: 'a@b.c', password: 'x' });
        const { error } = await tp.auth.updateUser({ password: 'new-secret', currentPassword: 'x' });
        expect(error).toBeNull();
        expect(calls[1]!.method).toBe('PUT');
        expect(calls[1]!.body).toEqual({ password: 'new-secret', current_password: 'x' });
        expect((await tp.auth.getSession()).data.session?.refresh_token).toBe('r2');
        expect(events).toContain('USER_UPDATED');
    });

    it('updateUser with data updates the profile without a new session', async () => {
        const profile = { ...user, name: 'Ada', role: 'member', has_password: true, identities: [] };
        const { tp, calls } = client(json(tokenResponse('r1')), json(profile));
        const events: string[] = [];
        tp.auth.onAuthStateChange((e) => events.push(e));
        await tp.auth.signInWithPassword({ email: 'a@b.c', password: 'x' });
        const { data, error } = await tp.auth.updateUser({ data: { name: 'Ada' } });
        expect(error).toBeNull();
        expect(data?.user.name).toBe('Ada');
        expect(data?.session?.refresh_token).toBe('r1');
        expect(calls[1]!.url).toBe(`${URL_}/auth/v1/${REF}/user`);
        expect(calls[1]!.body).toEqual({ data: { name: 'Ada' } });
        expect((await tp.auth.getSession()).data.session?.user.name).toBe('Ada');
        expect(events).toContain('USER_UPDATED');
    });

    it('updateUser reports refused profile fields', async () => {
        const refused = { error: { code: 'read_only_column', message: 'column role is read-only for clients' } };
        const { tp } = client(json(tokenResponse('r1')), json(refused, 400));
        await tp.auth.signInWithPassword({ email: 'a@b.c', password: 'x' });
        const { error } = await tp.auth.updateUser({ data: { role: 'admin' } });
        expect(error?.code).toBe('read_only_column');
        expect(error?.status).toBe(400);
    });

    it('lets one tab refresh and the others adopt its session', async () => {
        const { store, storage } = memoryStorage();
        const listeners: ((e: { key: string | null }) => void)[] = [];
        const g = globalThis as unknown as Record<string, unknown>;
        const saved = { localStorage: g.localStorage, addEventListener: g.addEventListener };
        g.localStorage = storage;
        g.addEventListener = (type: string, cb: (e: { key: string | null }) => void) => type === 'storage' && listeners.push(cb);
        try {
            const key = `tidepool.auth.${REF}`;
            store.set(key, JSON.stringify({ ...tokenResponse('r1'), expires_at: Math.floor(Date.now() / 1000) + 3600 }));
            const fresh = tokenResponse('r2');
            const a = mockFetch(json(fresh));
            const b = mockFetch();
            const tabA = createClient(URL_, REF, KEY, { fetch: a.fetch });
            const tabB = createClient(URL_, REF, KEY, { fetch: b.fetch });
            const events: string[] = [];
            tabB.auth.onAuthStateChange((e) => events.push(e));

            await tabA.auth.refreshSession();
            expect(JSON.parse(store.get(key)!).refresh_token).toBe('r2');

            // Tab B refreshes before it hears about it: it takes the stored session instead of spending r1.
            const res = await tabB.auth.refreshSession();
            expect(res.data?.session.refresh_token).toBe('r2');
            expect(b.calls).toHaveLength(0);
            expect(events).toContain('TOKEN_REFRESHED');

            for (const l of listeners) l({ key });
            store.delete(key);
            for (const l of listeners) l({ key });
            expect(events.at(-1)).toBe('SIGNED_OUT');
        } finally {
            g.localStorage = saved.localStorage;
            g.addEventListener = saved.addEventListener;
        }
    });
});

describe('storage', () => {
    it('uploads with PUT and the blob type', async () => {
        const { tp, calls } = client(json({ bucket: 'avatars', name: 'me.png', size: 3 }));
        const { data } = await tp.storage.from('avatars').upload('people/me.png', new Blob(['abc'], { type: 'image/png' }));
        expect(calls[0]!.method).toBe('PUT');
        expect(calls[0]!.url).toBe(`${URL_}/storage/v1/${REF}/object/avatars/people/me.png`);
        expect(calls[0]!.headers['Content-Type']).toBe('image/png');
        expect(data?.path).toBe('people/me.png');
    });

    it('builds public and transform URLs', () => {
        const { tp } = client();
        const b = tp.storage.from('avatars');
        expect(b.getPublicUrl('a b.png').data.publicUrl).toBe(`${URL_}/storage/v1/${REF}/object/avatars/a%20b.png`);
        expect(b.getPublicUrl('me.png', { transform: { width: 256, format: 'webp', quality: 80 } }).data.publicUrl).toBe(
            `${URL_}/storage/v1/${REF}/render/avatars/me.png?width=256&format=webp&quality=80`,
        );
    });

    it('downloads a transformed image from the renderer', async () => {
        const { tp, calls } = client(new Response(new Blob(['x']), { status: 200, headers: { 'content-type': 'image/webp' } }));
        const { data } = await tp.storage.from('avatars').download('me.png', { transform: { width: 64 } });
        expect(data).toBeInstanceOf(Blob);
        expect(calls[0]!.url).toBe(`${URL_}/storage/v1/${REF}/render/avatars/me.png?width=64`);
    });

    it('lists objects through the management API', async () => {
        const { tp, calls } = client(json([{ name: 'a.png' }]));
        const { data } = await tp.storage.from('avatars').list('people/', { limit: 10, offset: 20 });
        expect(data).toEqual([{ name: 'a.png' }]);
        expect(calls[0]!.url).toBe(`${URL_}/api/v1/projects/${REF}/buckets/avatars/objects?prefix=people%2F&limit=10&offset=20`);
    });

    it('says how long to wait when uploads are throttled', async () => {
        const { tp } = client(
            json({ error: { code: 'too_many_requests', message: 'too many uploads' } }, 429, { 'Retry-After': '7' }),
        );
        const { error } = await tp.storage.from('avatars').upload('u1/me.png', 'x');
        expect(error).toMatchObject({ status: 429, code: 'too_many_requests', retry_after: 7 });
    });

    it('refuses paths with dot segments, which would leave the storage route', async () => {
        const { tp, calls } = client();
        const bucket = tp.storage.from('avatars');
        const removed = await bucket.remove(['../../../../../api/v1/projects/x/buckets/prod']);
        expect(removed.error?.code).toBe('invalid_path');
        expect((await bucket.upload('a/./b.png', 'x')).error?.code).toBe('invalid_path');
        expect(calls).toHaveLength(0);
    });

    it('removes each path', async () => {
        const { tp, calls } = client(new Response(null, { status: 204 }), json({ error: { code: 'not_found', message: 'gone' } }, 404));
        const { data } = await tp.storage.from('avatars').remove(['a.png', 'b.png']);
        expect(data).toEqual(['a.png', 'b.png']);
        expect(calls.map((c) => c.method)).toEqual(['DELETE', 'DELETE']);
    });
});

describe('functions', () => {
    it('invokes with a JSON body and parses JSON', async () => {
        const { tp, calls } = client(json({ hello: 'x' }));
        const { data } = await tp.functions.invoke<{ hello: string }>('hello', { body: { name: 'x' } });
        expect(data).toEqual({ hello: 'x' });
        expect(calls[0]!.url).toBe(`${URL_}/functions/v1/${REF}/hello`);
        expect(calls[0]!.method).toBe('POST');
        expect(calls[0]!.headers['Content-Type']).toBe('application/json');
        expect(calls[0]!.body).toEqual({ name: 'x' });
    });

    it('supports sub-paths, query and other methods', async () => {
        const { tp, calls } = client(new Response('ok', { headers: { 'content-type': 'text/plain' } }));
        const { data } = await tp.functions.invoke('orders/42', { method: 'GET', query: { full: '1' } });
        expect(data).toBe('ok');
        expect(calls[0]!.url).toBe(`${URL_}/functions/v1/${REF}/orders/42?full=1`);
    });

    it('refuses slugs with dot segments, which would leave the functions route', async () => {
        const { tp, calls } = client();
        const { error } = await tp.functions.invoke(`../../../api/v1/projects/${REF}/sql`, { body: { query: 'DROP TABLE x' } });
        expect(error?.code).toBe('invalid_path');
        expect(calls).toHaveLength(0);
    });

    it('returns rejections as errors', async () => {
        const { tp } = client(json({ error: { code: 'rejected', message: 'nope' } }, 403));
        const { error } = await tp.functions.invoke('hello');
        expect(error).toMatchObject({ code: 'rejected', message: 'nope', status: 403 });
    });
});

// ---------------------------------------------------------------------------
// Realtime
// ---------------------------------------------------------------------------

class FakeSocket {
    static instances: FakeSocket[] = [];
    readyState = 0;
    sent: Record<string, unknown>[] = [];
    onopen: (() => void) | null = null;
    onmessage: ((e: { data: string }) => void) | null = null;
    onclose: ((e: { code: number; reason: string }) => void) | null = null;
    onerror: (() => void) | null = null;

    constructor(readonly url: string) {
        FakeSocket.instances.push(this);
    }
    send(data: string) {
        this.sent.push(JSON.parse(data) as Record<string, unknown>);
    }
    close() {
        this.readyState = 3;
    }
    open() {
        this.readyState = 1;
        this.onopen?.();
    }
    receive(msg: unknown) {
        this.onmessage?.({ data: JSON.stringify(msg) });
    }
    drop(code = 1006, reason = '') {
        this.readyState = 3;
        this.onclose?.({ code, reason });
    }
}

describe('realtime', () => {
    beforeEach(() => {
        FakeSocket.instances = [];
        vi.useFakeTimers();
    });
    afterEach(() => {
        vi.useRealTimers();
    });

    function rt() {
        return createClient('http://localhost:8080', REF, KEY, {
            fetch: mockFetch().fetch,
            auth: { persistSession: false },
            realtime: { WebSocket: FakeSocket as unknown as new (url: string) => WebSocket, heartbeatIntervalMs: 1000 },
        });
    }

    it('connects with the key, subscribes and dispatches changes', () => {
        const tp = rt();
        const changes: Change[] = [];
        const statuses: string[] = [];
        tp.channel('todos')
            .on('change', { table: 'todos', event: 'INSERT', filter: 'done=eq.false' }, (c) => changes.push(c))
            .subscribe((s) => statuses.push(s));

        const ws = FakeSocket.instances[0]!;
        expect(ws.url).toBe(`ws://localhost:8080/realtime/v1/${REF}?apikey=${KEY}`);
        ws.open();
        const sub = ws.sent[0]!;
        expect(sub).toMatchObject({ type: 'subscribe', table: 'todos', events: ['INSERT'], filter: 'done=eq.false' });

        ws.receive({ type: 'ack', id: sub.id });
        expect(statuses).toEqual(['SUBSCRIBED']);

        const change = { project: REF, table: 'todos', type: 'INSERT', record: { id: 1 }, old_record: null, count: 1, source: 'rest', commit_timestamp: '2026-01-01T00:00:00Z' };
        ws.receive({ type: 'change', id: sub.id, change });
        ws.receive({ type: 'change', id: 'someone-else', change });
        expect(changes).toEqual([change]);
    });

    it('joins for broadcast and presence, sends and receives', () => {
        const tp = rt();
        const got: unknown[] = [];
        let members: unknown[] = [];
        const ch = tp
            .channel('room1')
            .on('broadcast', { event: 'cursor' }, (m) => got.push(m.payload))
            .on('presence', (m) => (members = m))
            .subscribe();
        const ws = FakeSocket.instances[0]!;
        ws.open();
        expect(ws.sent[0]).toEqual({ type: 'join', channel: 'room1' });

        ch.send({ event: 'cursor', payload: { x: 1 } });
        expect(ws.sent[1]).toEqual({ type: 'broadcast', channel: 'room1', event: 'cursor', payload: { x: 1 } });
        ch.track({ user: 'me' });
        expect(ws.sent[2]).toEqual({ type: 'join', channel: 'room1', presence: { user: 'me' } });

        ws.receive({ type: 'broadcast', channel: 'room1', event: 'cursor', payload: { x: 2 } });
        ws.receive({ type: 'broadcast', channel: 'room1', event: 'other', payload: {} });
        ws.receive({ type: 'broadcast', channel: 'room2', event: 'cursor', payload: {} });
        expect(got).toEqual([{ x: 2 }]);

        ws.receive({ type: 'presence', channel: 'room1', members: [{ id: 'c1', presence: { user: 'me' } }] });
        expect(members).toEqual([{ id: 'c1', presence: { user: 'me' } }]);

        tp.removeChannel(ch);
        expect(ws.sent.at(-1)).toEqual({ type: 'leave', channel: 'room1' });
    });

    it('queues broadcasts sent before the socket opens', () => {
        const tp = rt();
        const ch = tp.channel('room1').on('broadcast', { event: '*' }, () => {}).subscribe();
        expect(ch.send({ event: 'hello' })).toBe('queued');
        const ws = FakeSocket.instances[0]!;
        ws.open();
        expect(ws.sent).toContainEqual({ type: 'broadcast', channel: 'room1', event: 'hello', payload: {} });
    });

    it('reconnects with backoff and resubscribes', () => {
        const tp = rt();
        const states: string[] = [];
        tp.realtime.onConnectionChange((s) => states.push(s));
        tp.channel('c').on('change', { table: '*' }, () => {}).subscribe();
        const first = FakeSocket.instances[0]!;
        first.open();
        expect(first.sent[0]).toMatchObject({ type: 'subscribe', table: '*', events: ['INSERT', 'UPDATE', 'DELETE'] });

        first.drop();
        expect(states).toEqual(['connecting', 'open', 'closed']);
        expect(FakeSocket.instances).toHaveLength(1);

        vi.advanceTimersByTime(1100);
        const second = FakeSocket.instances[1]!;
        expect(second).toBeDefined();
        second.open();
        expect(second.sent[0]).toMatchObject({ type: 'subscribe', table: '*' });
        expect(states.at(-1)).toBe('open');
    });

    it('pings and closes a socket that stops answering', () => {
        const tp = rt();
        tp.channel('c').on('change', { table: 't' }, () => {}).subscribe();
        const ws = FakeSocket.instances[0]!;
        const close = vi.spyOn(ws, 'close');
        ws.open();
        vi.advanceTimersByTime(1000);
        expect(ws.sent.at(-1)).toEqual({ type: 'ping' });
        vi.advanceTimersByTime(1000);
        expect(close).toHaveBeenCalled();
    });

    it('hands a refreshed token to the open socket', async () => {
        const fresh = tokenResponse('r2');
        const m = mockFetch(json(tokenResponse('r1')), json(fresh));
        const tp = createClient('http://localhost:8080', REF, KEY, {
            fetch: m.fetch,
            auth: { persistSession: false },
            realtime: { WebSocket: FakeSocket as unknown as new (url: string) => WebSocket },
        });
        await tp.auth.signInWithPassword({ email: 'a@b.c', password: 'x' });
        tp.channel('c').on('change', { table: 't' }, () => {}).subscribe();
        const ws = FakeSocket.instances[0]!;
        ws.open();

        await tp.auth.refreshSession();
        expect(ws.sent.at(-1)).toEqual({ type: 'access_token', access_token: fresh.access_token });
        expect(FakeSocket.instances).toHaveLength(1);
    });

    it('refreshes and reconnects when the server closes for an expired token', async () => {
        const fresh = tokenResponse('r2');
        const m = mockFetch(json(tokenResponse('r1')), json(fresh));
        const tp = createClient('http://localhost:8080', REF, KEY, {
            fetch: m.fetch,
            auth: { persistSession: false },
            realtime: { WebSocket: FakeSocket as unknown as new (url: string) => WebSocket },
        });
        await tp.auth.signInWithPassword({ email: 'a@b.c', password: 'x' });
        tp.channel('c').on('change', { table: 't' }, () => {}).subscribe();
        const first = FakeSocket.instances[0]!;
        first.open();

        first.drop(4001, 'token expired');
        await vi.advanceTimersByTimeAsync(0);
        expect(m.calls[1]!.url).toContain('grant_type=refresh_token');
        const second = FakeSocket.instances[1]!;
        expect(second.url).toContain(`apikey=${encodeURIComponent(fresh.access_token)}`);
    });

    it('keeps one heartbeat across auth changes and stops it when all channels go', () => {
        const tp = rt();
        tp.channel('c').on('change', { table: 't' }, () => {}).subscribe();
        FakeSocket.instances[0]!.open();
        const timers = vi.getTimerCount();
        tp.realtime.setAuth();
        FakeSocket.instances[1]!.open();
        tp.realtime.setAuth();
        FakeSocket.instances[2]!.open();
        expect(vi.getTimerCount()).toBe(timers);
        tp.removeAllChannels();
        expect(vi.getTimerCount()).toBe(0);
    });

    it('closes the socket when the last channel is removed', () => {
        const tp = rt();
        const ch = tp.channel('c').on('change', { table: 't' }, () => {}).subscribe();
        const ws = FakeSocket.instances[0]!;
        ws.open();
        tp.removeChannel(ch);
        expect(ws.sent.at(-1)).toMatchObject({ type: 'unsubscribe' });
        expect(tp.realtime.state).toBe('closed');
        expect(tp.getChannels()).toHaveLength(0);
    });
});

describe('OAuth sign-in', () => {
    it('sends the user to the provider with a PKCE challenge and exchanges the code once', async () => {
        const { store, storage } = memoryStorage();
        const m = mockFetch(json(tokenResponse('r1')));
        const tp = createClient(URL_, REF, KEY, { fetch: m.fetch, auth: { storage } });

        const { data, error } = await tp.auth.signInWithOAuth({
            provider: 'github',
            options: { redirectTo: 'https://app.example.com/callback', skipBrowserRedirect: true },
        });
        expect(error).toBeNull();
        const url = new URL(data!.url);
        expect(url.origin + url.pathname).toBe(`${URL_}/auth/v1/${REF}/authorize`);
        expect(url.searchParams.get('provider')).toBe('github');
        expect(url.searchParams.get('redirect_to')).toBe('https://app.example.com/callback');
        expect(url.searchParams.get('code_challenge_method')).toBe('S256');
        const verifier = store.get(`tidepool.auth.${REF}-code-verifier`)!;
        const digest = new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(verifier)));
        const challenge = btoa(String.fromCharCode(...digest)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
        expect(url.searchParams.get('code_challenge')).toBe(challenge);

        const signedIn = await tp.auth.exchangeCodeForSession('one-time');
        expect(signedIn.data?.user).toEqual(user);
        expect(m.calls[0]!.url).toBe(`${URL_}/auth/v1/${REF}/token?grant_type=pkce`);
        expect(m.calls[0]!.headers.Authorization).toBe(KEY_AUTH);
        expect(m.calls[0]!.body).toEqual({ auth_code: 'one-time', code_verifier: verifier });
        expect(store.has(`tidepool.auth.${REF}-code-verifier`)).toBe(false);

        const again = await tp.auth.exchangeCodeForSession('one-time');
        expect(again.error?.code).toBe('no_verifier');
    });

    it('exchanges a code once when the callback runs twice at the same time', async () => {
        const { storage } = memoryStorage();
        const m = mockFetch(json(tokenResponse('r1')), json({ error: { code: 'invalid_grant', message: 'used' } }, 400));
        const tp = createClient(URL_, REF, KEY, { fetch: m.fetch, auth: { storage } });
        await tp.auth.signInWithOAuth({ provider: 'github', options: { skipBrowserRedirect: true } });

        const [first, second] = await Promise.all([tp.auth.exchangeCodeForSession('one-time'), tp.auth.exchangeCodeForSession('one-time')]);
        expect(first.error).toBeNull();
        expect(second.error).toBeNull();
        expect(second.data?.user).toEqual(user);
        expect(m.calls).toHaveLength(1);
    });

    it('links a provider to the signed-in user with a PKCE challenge', async () => {
        const { store, storage } = memoryStorage();
        const m = mockFetch(
            json(tokenResponse('r1')),
            json({ url: 'https://github.com/login/oauth/authorize?state=s' }),
        );
        const tp = createClient(URL_, REF, KEY, { fetch: m.fetch, auth: { storage } });
        await tp.auth.signInWithPassword({ email: 'a@b.c', password: 'x' });

        const { data, error } = await tp.auth.linkIdentity({
            provider: 'github',
            redirectTo: 'https://app.example.com/callback',
            skipBrowserRedirect: true,
        });
        expect(error).toBeNull();
        expect(data?.url).toBe('https://github.com/login/oauth/authorize?state=s');
        const call = m.calls[1]!;
        expect(call.method).toBe('POST');
        expect(call.url).toBe(`${URL_}/auth/v1/${REF}/user/identities`);
        expect(call.headers.Authorization).toMatch(/^Bearer h\./);
        const body = call.body as Record<string, string>;
        expect(body.provider).toBe('github');
        expect(body.redirect_to).toBe('https://app.example.com/callback');
        expect(body.code_challenge_method).toBe('S256');
        expect(store.has(`tidepool.auth.${REF}-code-verifier`)).toBe(true);
    });

    it('linkIdentity needs a signed-in user', async () => {
        const { tp, calls } = client();
        const { error } = await tp.auth.linkIdentity({ provider: 'github' });
        expect(error?.code).toBe('no_session');
        expect(calls).toHaveLength(0);
    });

    it('unlinks a provider and keeps the updated user', async () => {
        const unlinked = { ...user, has_password: true, identities: [] };
        const { tp, calls } = client(
            json(tokenResponse('r1')),
            json(unlinked),
            json({ error: { code: 'bad_request', message: 'it is the only way to sign in' } }, 400),
        );
        await tp.auth.signInWithPassword({ email: 'a@b.c', password: 'x' });
        const { data, error } = await tp.auth.unlinkIdentity('github');
        expect(error).toBeNull();
        expect(data?.user.identities).toEqual([]);
        expect(calls[1]!.method).toBe('DELETE');
        expect(calls[1]!.url).toBe(`${URL_}/auth/v1/${REF}/user/identities/github`);
        expect((await tp.auth.getSession()).data.session?.user.identities).toEqual([]);

        const last = await tp.auth.unlinkIdentity({ provider: 'google' });
        expect(last.error?.status).toBe(400);
    });
});

describe('integers beyond 2^53', () => {
    it('come back exact, as strings', async () => {
        const body = '[{"id":9007199254740993,"n":1,"r":0.12345678901234567,"s":"9007199254740993"}]';
        const { tp } = client(new Response(body, { headers: { 'content-type': 'application/json' } }));
        const { data } = await tp.from('items').select('*');
        expect(data).toEqual([{ id: '9007199254740993', n: 1, r: 0.12345678901234567, s: '9007199254740993' }]);
    });
});

describe('a fetch with its own response class', () => {
    /** Like expo/fetch in React Native: the shape of a Response, but not an instance of it. */
    const foreign = (body: unknown, status = 200) => {
        const res = json(body, status);
        return { ok: res.ok, status, headers: res.headers, text: () => res.text(), json: () => res.json() } as unknown as Response;
    };

    it('reads data and errors', async () => {
        const { tp } = client(foreign([{ id: 1 }]), foreign({ error: { code: 'forbidden', message: 'no' } }, 403));
        expect((await tp.from('todos').select()).data).toEqual([{ id: 1 }]);
        expect((await tp.from('todos').select()).error).toMatchObject({ code: 'forbidden', status: 403 });
    });

    it('signs in', async () => {
        const user = { id: 'u1', email: 'ada@example.com' };
        const { tp } = client(foreign({ access_token: 'a.b.c', refresh_token: 'r', expires_in: 3600, user }));
        const { data, error } = await tp.auth.signInWithPassword({ email: user.email, password: 'secret' });
        expect(error).toBeNull();
        expect(data?.user).toMatchObject(user);
    });
});
