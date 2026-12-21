/** What each scope lets a token do. Keep in sync with models/token.go. */
export const SCOPE_INFO: Record<string, string> = {
    'projects:read': 'List projects and read their settings',
    'projects:create': 'Create new projects',
    'projects:delete': 'Delete projects',
    'data:read': 'Read rows through REST, vector search and MCP',
    'data:write': 'Insert, update and delete rows',
    'schema:write': 'Create, alter and drop tables, columns and indexes',
    sql: 'Run raw SQL (full read and write access)',
    'functions:write': 'Create, edit and invoke Go functions and set secrets',
    'webhooks:write': 'Manage webhooks and read deliveries',
    realtime: 'Subscribe to row changes, broadcast and presence',
    'auth:admin': 'Manage end users',
    'storage:write': 'Manage buckets and upload or delete objects',
};

export const ANON_SCOPES = ['data:read', 'realtime'];

/** The only scopes an anon (publishable) key may hold. Keep in sync with models.AnonAllowedScopes. */
export const ANON_ALLOWED_SCOPES = ['data:read', 'data:write', 'realtime'];
