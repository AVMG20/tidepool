# MCP & agents

Every dashboard feature is also an [MCP](https://modelcontextprotocol.io) tool, so an agent can design a schema, load data, write Go functions and read their logs on its own. Tidepool speaks MCP over Streamable HTTP.

## Pointing an agent at the docs

Every Tidepool install serves its docs as plain text for agents. Tell the agent where to start:

```text
Use Tidepool as the backend for this app. Read https://your-tidepool.example.com/skill.md first
and follow its links when you need more.

Project "Shop": ref abcdefghijklmnopqrst, API URL https://your-tidepool.example.com, anon key tp_anon_...
MCP server: https://your-tidepool.example.com/mcp/abcdefghijklmnopqrst
```

The project's **Connect** dialog and **MCP** page fill in this prompt for you, along with an `AGENTS.md` section.

| URL | What it is |
| --- | --- |
| `/skill.md` | The short guide: connect, model data, hooks, the JS client. Links to everything else. |
| `/llms.txt` | Every docs page, one line each. |
| `/llms-full.txt` | Every docs page in one file. |
| `/docs/<page>.md` | One page as Markdown, such as `/docs/js-client.md` or `/docs/hooks.md`. |

To make Claude Code load the guide by itself whenever you work on a Tidepool app, install it as a skill:

```bash
mkdir -p ~/.claude/skills/tidepool && \
  curl -fsSL https://your-tidepool.example.com/skill.md -o ~/.claude/skills/tidepool/SKILL.md
```

## Choosing a server

| URL | Token | Reaches |
| --- | --- | --- |
| `/mcp/<ref>` | a project token (`tp_sk_…`) | one project |
| `/mcp` | an account token (`tp_pat_…`) | all your projects; can create and delete projects |

On the account server every project tool takes a `project` argument with the ref.

## Creating a token

Create a project token on the project's **API keys** page, or an account token under **Account tokens**. Give each agent its own token with the scopes it needs. See [Tokens & scopes](/docs/tokens).

## Claude Code

```bash
claude mcp add --transport http tidepool https://your-tidepool.example.com/mcp/<ref> \
  --header "Authorization: Bearer tp_sk_..."
```

For the account server, use `/mcp` and a `tp_pat_…` token. Run `/mcp` in Claude Code to check the connection.

## Cursor

Add to `.cursor/mcp.json`:

```json
{
  "mcpServers": {
    "tidepool": {
      "url": "https://your-tidepool.example.com/mcp/<ref>",
      "headers": { "Authorization": "Bearer tp_sk_..." }
    }
  }
}
```

## VS Code

Add to `.vscode/mcp.json`:

```json
{
  "servers": {
    "tidepool": {
      "type": "http",
      "url": "https://your-tidepool.example.com/mcp/<ref>",
      "headers": { "Authorization": "Bearer tp_sk_..." }
    }
  }
}
```

## Other clients

Clients that only launch local processes can use the `mcp-remote` bridge:

```json
{
  "mcpServers": {
    "tidepool": {
      "command": "npx",
      "args": ["-y", "mcp-remote", "https://your-tidepool.example.com/mcp/<ref>", "--header", "Authorization:Bearer tp_sk_..."]
    }
  }
}
```

## Calling a tool by hand

The server takes JSON-RPC 2.0 `POST` requests, which is handy for debugging.

```bash
curl https://your-tidepool.example.com/mcp/<ref> \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "list_tables", "arguments": {}}}'
```

Use `"method": "tools/list"` to see every tool with its schema.

## Tools

| Area | Tools |
| --- | --- |
| Projects | `list_projects`, `create_project`, `delete_project`, `get_project`, `rename_project`, `set_project_features` |
| Schema | `list_tables`, `describe_table`, `create_table`, `rename_table`, `drop_table`, `add_column`, `alter_column`, `rename_column`, `drop_column`, `create_index`, `drop_index` |
| Rows | `select_rows`, `insert_rows`, `update_rows`, `delete_rows`, `vector_search`, `execute_sql` |
| Saved queries | `list_saved_queries`, `create_saved_query`, `update_saved_query`, `delete_saved_query` |
| Backups | `list_backups`, `create_backup`, `restore_backup`, `delete_backup` |
| Functions | `list_functions`, `get_function`, `create_function`, `update_function`, `delete_function`, `run_tests`, `invoke_function`, `get_function_logs`, `get_sdk_reference` |
| Jobs & schedules | `list_schedules`, `queue_job`, `list_jobs`, `retry_job`, `delete_job` |
| Logs | `get_project_logs` |
| Secrets | `list_secrets`, `set_secret`, `delete_secret` |
| Webhooks | `list_webhooks`, `create_webhook`, `update_webhook`, `delete_webhook`, `list_webhook_deliveries`, `test_webhook` |
| Storage | `list_buckets`, `create_bucket`, `update_bucket`, `delete_bucket`, `list_objects`, `upload_object`, `read_object`, `delete_object`, `get_object_url` |
| Users & keys | `list_users`, `create_user`, `issue_user_token`, `sign_out_user`, `delete_user`, `list_tokens`, `create_token`, `delete_token` |
| OAuth sign-in | `list_oauth_providers`, `create_oauth_provider`, `update_oauth_provider`, `delete_oauth_provider`, `set_auth_redirect_urls` |
| Docs | `get_docs`, `get_openapi`, `get_llms_txt`, `get_realtime_info` |

`list_projects`, `create_project` and `delete_project` exist only on the account server. Tools respect the token's scopes, and writes run the same hooks as REST, with `source: "mcp"`. `execute_sql` is raw SQL: it skips hooks and validation rules. Saved queries and backups need the `sql` scope.

`select_rows` and `vector_search` return [related rows](/docs/rest#related-rows) too, with columns such as `["title", "comments(id,body)"]`.

### Tests

`create_function` and `update_function` only take new `source` that has passing [tests](/docs/functions#testing-a-function): the agent sends `tests` along, or keeps the ones the function already has. They run on an empty copy of the database, and when one fails nothing is deployed and the agent gets the failed lines back. For code that tests can't cover it can pass `skip_tests: true`. `run_tests` runs the tests of the whole project, one function or a single test.

### Saved queries

Saved queries are the snippets in the dashboard's SQL editor, so an agent can leave useful queries behind:

```json
{"name": "create_saved_query", "arguments": {"name": "Unpaid orders", "sql": "SELECT * FROM orders WHERE status = 'pending'"}}
```

`restore_backup` replaces the whole database. It backs up the current one first and returns it as `safety_backup`; see [Backups](/docs/backups).

## Giving the agent context

Point the agent at `llms.txt`, a compact guide to the project: URLs, auth, every table with example calls, the realtime protocol, the function SDK and the MCP URL.

```bash
curl https://your-tidepool.example.com/api/v1/projects/<ref>/llms.txt \
  -H "Authorization: Bearer tp_sk_..."
```

Over MCP, the agent can call `get_llms_txt`, `get_sdk_reference` and `get_docs` (any docs page, such as `js-client`) itself.

## Tips for agent workflows

- Ask the agent to put invariants in `before_*` hooks and cover them with tests. Have it call `run_tests` after a schema change.
- Have it move slow work (emails, embeddings, API calls) into a `Job` queued with `ctx.Queue`, or onto `schedules`, and check `list_jobs` for failures.
- After a change, have it check `get_project_logs` with `level: "error"` for failed requests, functions, jobs and webhooks.
- Have it `create_backup` before a risky migration.
- After a schema change, have it `describe_table`, insert a sample row and read it back.
- Watch along on the dashboard's **Realtime** page.
- Scope tokens down: an agent that only answers questions needs `data:read`, not `schema:write`.
