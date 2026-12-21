import { createClient, type TidepoolClient } from '@tidepool/js';
import { usePage } from '@inertiajs/vue3';
import type { ProjectProps } from '@/types';

const clients = new Map<string, TidepoolClient>();

/**
 * The dashboard's own @tidepool/js client for the current project, using the
 * page's service JWT. The dashboard dogfoods the client for REST, storage and
 * realtime. Requests go to this origin so no CORS is involved.
 */
export function useTidepool(): TidepoolClient {
    const page = usePage<ProjectProps>();
    const { project, token } = page.props;
    const key = `${project.ref}:${token}`;
    let tp = clients.get(key);
    if (!tp) {
        for (const [k, c] of clients) {
            if (k.startsWith(`${project.ref}:`)) {
                c.removeAllChannels();
                clients.delete(k);
            }
        }
        tp = createClient(window.location.origin, project.ref, token, { auth: { persistSession: false } });
        clients.set(key, tp);
    }
    return tp;
}
