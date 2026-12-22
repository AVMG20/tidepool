/**
 * The MCP tools Tidepool exposes, grouped for display. The account server
 * (/mcp) adds the project tools with a `project` argument plus the
 * account-only tools; the project server (/mcp/{ref}) scopes them to one
 * project.
 */
export interface McpTool {
    name: string;
    description: string;
    scope?: string;
    accountOnly?: boolean;
}

export const mcpToolGroups: { title: string; tools: McpTool[] }[] = [
    {
        title: 'Projects',
        tools: [
            { name: 'list_projects', description: 'List the projects this account owns.', scope: 'projects:read', accountOnly: true },
            { name: 'create_project', description: 'Create a project and return its anon and service keys.', scope: 'projects:create', accountOnly: true },
            { name: 'get_project', description: 'Project details and usage stats.' },
            { name: 'set_project_features', description: 'Show or hide optional dashboard sections; APIs keep working.' },
        ],
    },
    {
        title: 'Schema',
        tools: [
            { name: 'list_tables', description: 'Every table and view with columns and row counts.', scope: 'data:read' },
            { name: 'describe_table', description: 'Columns, types, keys, references and indexes of one table.', scope: 'data:read' },
            { name: 'create_table', description: 'Create a table from column definitions (vector, JSON, uuid…).', scope: 'schema:write' },
            { name: 'alter_table', description: 'Rename a table, or add, change, rename and drop columns.', scope: 'schema:write' },
            { name: 'drop_table', description: 'Drop a table and its data.', scope: 'schema:write' },
            { name: 'create_index', description: 'Create a (unique) index on one or more columns.', scope: 'schema:write' },
            { name: 'drop_index', description: 'Drop an index by name.', scope: 'schema:write' },
        ],
    },
    {
        title: 'Data',
        tools: [
            { name: 'query_rows', description: 'Select rows with filters, ordering, paging and an exact count.', scope: 'data:read' },
            { name: 'insert_rows', description: 'Insert one or many rows; hooks run for each.', scope: 'data:write' },
            { name: 'update_rows', description: 'Update the rows matching filters.', scope: 'data:write' },
            { name: 'delete_rows', description: 'Delete the rows matching filters.', scope: 'data:write' },
            { name: 'vector_search', description: 'Nearest neighbours on an F32_BLOB column (cosine, l2, dot).', scope: 'data:read' },
            { name: 'execute_sql', description: 'Run one or more SQL statements; raw SQL skips hooks and validation rules.', scope: 'sql' },
        ],
    },
    {
        title: 'Saved queries and backups',
        tools: [
            { name: 'list_saved_queries', description: 'The SQL editor’s saved queries with their SQL.', scope: 'sql' },
            { name: 'create_saved_query', description: 'Save a named SQL query for the SQL editor.', scope: 'sql' },
            { name: 'update_saved_query', description: 'Rename a saved query or replace its SQL.', scope: 'sql' },
            { name: 'delete_saved_query', description: 'Delete a saved query.', scope: 'sql' },
            { name: 'list_backups', description: 'Database backups with their kind, size and download URL.', scope: 'sql' },
            { name: 'create_backup', description: 'Back up the database now, e.g. before a risky migration.', scope: 'sql' },
            { name: 'restore_backup', description: 'Replace the database with a backup (backs up the current one first).', scope: 'sql' },
            { name: 'delete_backup', description: 'Delete a stored backup.', scope: 'sql' },
        ],
    },
    {
        title: 'Functions',
        tools: [
            { name: 'list_functions', description: 'Functions with their flags, hooks and build status.', scope: 'functions:write' },
            { name: 'get_function', description: 'A function’s Go source, tests and settings.', scope: 'functions:write' },
            { name: 'create_function', description: 'Create a Go function with its tests; it deploys when they pass.', scope: 'functions:write' },
            { name: 'update_function', description: 'Change source, tests, hooks, schedules, or the http/public/enabled flags.', scope: 'functions:write' },
            { name: 'delete_function', description: 'Delete a function.', scope: 'functions:write' },
            { name: 'run_tests', description: 'Run the tests of every function, one function or one test.', scope: 'functions:write' },
            { name: 'invoke_function', description: 'Test-run a function with a request, a fake write or a job payload.', scope: 'functions:write' },
            { name: 'list_schedules', description: 'Every cron schedule with its function and next run.', scope: 'functions:write' },
            { name: 'queue_job', description: 'Queue a job for a function’s Job, optionally delayed.', scope: 'functions:write' },
            { name: 'list_jobs', description: 'Pending, running and failed jobs with their last error.', scope: 'functions:write' },
            { name: 'retry_job', description: 'Run a failed job again, or delete_job to drop it.', scope: 'functions:write' },
            { name: 'function_logs', description: 'Recent invocations and log lines.', scope: 'functions:write' },
            { name: 'get_project_logs', description: 'What ran and what failed: API errors, functions, jobs, webhooks.', scope: 'functions:write' },
            { name: 'set_secret', description: 'Set or delete a secret read with ctx.Env.', scope: 'functions:write' },
        ],
    },
    {
        title: 'Webhooks, storage and users',
        tools: [
            { name: 'manage_webhooks', description: 'List, create, update, delete and test webhooks; read deliveries.', scope: 'webhooks:write' },
            { name: 'manage_buckets', description: 'List, create, update and delete buckets (read/write rules, limits) and objects.', scope: 'data:write' },
            { name: 'manage_users', description: 'List, create and delete end users.', scope: 'auth:admin' },
        ],
    },
    {
        title: 'OAuth sign-in',
        tools: [
            { name: 'list_oauth_providers', description: 'The project’s sign-in providers, redirect allowlist and callback URL.', scope: 'auth:admin' },
            { name: 'create_oauth_provider', description: 'Offer sign-in with GitHub, Google, Discord or a custom provider.', scope: 'auth:admin' },
            { name: 'update_oauth_provider', description: 'Change a provider, or switch it on or off.', scope: 'auth:admin' },
            { name: 'delete_oauth_provider', description: 'Remove a provider; accounts stay.', scope: 'auth:admin' },
            { name: 'set_auth_redirect_urls', description: 'Replace the URLs sign-ins may redirect back to.', scope: 'auth:admin' },
        ],
    },
    {
        title: 'Docs',
        tools: [
            { name: 'get_openapi', description: 'The OpenAPI 3.1 document generated from the live schema.' },
            { name: 'get_docs', description: 'Any docs page as Markdown, such as the JS client or hooks.' },
        ],
    },
];
