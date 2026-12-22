import { toast } from 'vue-sonner';
import { useApi } from '@/composables/useApi';
import { useConfirm } from '@/composables/useConfirm';
import { pluralize } from '@/lib/format';
import type { UserRef } from './editor';

const TOKENS = 'Access tokens already issued keep working until they expire (at most an hour).';

/** What an admin can do with end users from their rows. Each resolves to whether anything changed. */
export function useUserActions() {
    const api = useApi();
    const confirm = useConfirm();
    const name = (users: UserRef[]) => (users.length === 1 ? users[0]!.label : pluralize(users.length, 'user'));

    async function each<T>(users: UserRef[], failed: string, call: (path: string) => ReturnType<typeof api.del<T>>) {
        const done: T[] = [];
        for (const u of users) {
            const res = await call(`/users/${encodeURIComponent(u.id)}`);
            if (res.error) {
                toast.error(`${failed} ${u.label}`, { description: res.error.message });
                break;
            }
            done.push(res.data);
        }
        return done;
    }

    async function signOut(users: UserRef[]): Promise<boolean> {
        const ok = await confirm({
            title: `Sign ${name(users)} out everywhere?`,
            description: `Ends all of their sessions, so they have to sign in again on every device. ${TOKENS}`,
            confirmText: 'Sign out everywhere',
            destructive: true,
        });
        if (!ok) return false;
        const done = await each<{ revoked: number }>(users, 'Could not sign out', (path) => api.del(`${path}/sessions`));
        if (done.length) {
            toast.success(`Ended ${pluralize(done.reduce((n, d) => n + d.revoked, 0), 'session')}`);
        }
        return done.length > 0;
    }

    async function remove(users: UserRef[]): Promise<boolean> {
        const ok = await confirm({
            title: `Delete ${name(users)}?`,
            description: `They can no longer sign in, and their sessions, connected accounts and users row are deleted. Rows they own in other tables stay. ${TOKENS}`,
            confirmText: users.length === 1 ? 'Delete user' : 'Delete users',
            destructive: true,
        });
        if (!ok) return false;
        const done = await each(users, 'Could not delete', (path) => api.del(path));
        if (done.length) toast.success(`Deleted ${pluralize(done.length, 'user')}`);
        return done.length > 0;
    }

    return { signOut, remove };
}
