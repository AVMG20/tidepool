# Backups

Download a project's database as a standard SQLite file, keep backups of it, and restore one. Snapshots are consistent and taken while the project keeps serving writes.

## Downloading the database

On **Settings**, click **Download**. Or call the API with a key that has the `sql` scope:

```bash
curl -OJ https://your-tidepool.example.com/api/v1/projects/<ref>/database/download \
  -H "Authorization: Bearer tp_sk_..."
```

You get `<ref>-20261221-093000.db`, a plain SQLite file:

```bash
sqlite3 <ref>-20261221-093000.db "select count(*) from todos"
```

It holds everything: your tables, end users (`_tp_users`) and column settings (`_tp_column_meta`). Turso's own `__turso_internal_mvcc_meta` table comes along; ignore it.

## Making a backup

Click **Back up now**, or:

```bash
curl -X POST https://your-tidepool.example.com/api/v1/projects/<ref>/backups \
  -H "Authorization: Bearer tp_sk_..."
```

```json
{ "id": "20261221-093000.123-manual", "kind": "manual", "created_at": "2026-12-21T09:30:00.123Z", "size_bytes": 81920 }
```

Manual backups always work. Each project keeps its last 10; older ones are removed.

## Automatic backups

An admin turns on daily backups for every project on the **Admin** page, and picks how many days to keep (7 by default). They are off by default.

| Kind | Made | Kept |
| --- | --- | --- |
| `auto` | once a day, when turned on | the retention (1–90 days) |
| `manual` | by **Back up now** or `POST /backups` | the last 10 |
| `pre_restore` | right before a restore | the last 3 |

Backups live in `TIDEPOOL_STORAGE_DIR/backups/<ref>/` and don't count toward a user's storage quota. Deleting a project deletes its backups.

## Restoring

Restoring replaces the whole database with the backup. The current database is backed up first (`pre_restore`), so restoring that one undoes it.

```bash
curl -X POST https://your-tidepool.example.com/api/v1/projects/<ref>/backups/20261221-093000.123-manual/restore \
  -H "Authorization: Bearer tp_sk_..."
```

```json
{ "restored": "20261221-093000.123-manual", "safety_backup": { "id": "20261221-101500.004-pre_restore", "kind": "pre_restore", ... } }
```

Realtime clients get a `SCHEMA` change. Functions, webhooks, keys and files are not part of the database, so a restore leaves them as they are.

## API

| Request | |
| --- | --- |
| `GET /api/v1/projects/<ref>/database/download` | a fresh snapshot of the live database |
| `GET /api/v1/projects/<ref>/backups` | backups, newest first |
| `POST /api/v1/projects/<ref>/backups` | make a manual backup |
| `GET /api/v1/projects/<ref>/backups/<id>/download` | download a backup |
| `POST /api/v1/projects/<ref>/backups/<id>/restore` | restore a backup |
| `DELETE /api/v1/projects/<ref>/backups/<id>` | delete a backup |

All need the `sql` scope; the anon key can't use them. Agents use the MCP tools `list_backups`, `create_backup`, `restore_backup` and `delete_backup`.
