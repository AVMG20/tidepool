import {

    BookOpen,
    Bot,
    Code2,
    Database,
    FolderOpen,
    Home,
    KeyRound,
    Radio,
    Settings,
    Table2,
    Terminal,
    Users,
    Webhook,
} from '@lucide/vue';
import type { Component } from 'vue';

export interface NavItem {
    key: string;
    label: string;
    icon: Component;
    path: string;
    description: string;
}

/** The project's left icon rail, in Supabase order. Paths are relative to /project/{ref}. */
export const projectNav: NavItem[][] = [
    [{ key: 'overview', label: 'Project overview', icon: Home, path: '', description: 'Stats and quick start' }],
    [
        { key: 'editor', label: 'Table editor', icon: Table2, path: '/editor', description: 'Browse and edit rows' },
        { key: 'sql', label: 'SQL editor', icon: Terminal, path: '/sql', description: 'Run SQL against your database' },
        { key: 'database', label: 'Database', icon: Database, path: '/database', description: 'Schema, relations and indexes' },
    ],
    [
        { key: 'auth', label: 'Authentication', icon: Users, path: '/auth', description: 'End users' },
        { key: 'storage', label: 'Storage', icon: FolderOpen, path: '/storage', description: 'Buckets, files and images' },
        { key: 'functions', label: 'Functions', icon: Code2, path: '/functions', description: 'Go functions and hooks' },
        { key: 'realtime', label: 'Realtime', icon: Radio, path: '/realtime', description: 'Live change inspector' },
        { key: 'webhooks', label: 'Webhooks', icon: Webhook, path: '/webhooks', description: 'Outbound change events' },
    ],
    [
        { key: 'api-keys', label: 'API keys', icon: KeyRound, path: '/api-keys', description: 'Keys and scopes' },
        { key: 'docs', label: 'API docs', icon: BookOpen, path: '/docs', description: 'Generated from your schema' },
        { key: 'mcp', label: 'MCP & agents', icon: Bot, path: '/mcp', description: 'Connect an AI agent' },
        { key: 'settings', label: 'Project settings', icon: Settings, path: '/settings', description: 'Rename or delete' },
    ],
];

export const allProjectNav = projectNav.flat();

export function activeNavKey(url: string, ref: string): string {
    const base = `/project/${ref}`;
    const rest = url.split('?')[0]!.slice(base.length);
    if (!rest || rest === '/') return 'overview';
    const match = allProjectNav.find((n) => n.path && (rest === n.path || rest.startsWith(n.path + '/')));
    return match?.key ?? 'overview';
}

