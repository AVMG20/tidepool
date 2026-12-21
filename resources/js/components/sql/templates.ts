export interface SqlTemplate {
    name: string;
    description: string;
    sql: string;
}

/** Starting points in the SQL editor's sidebar. All run on Turso (SQLite dialect). */
export const sqlTemplates: SqlTemplate[] = [
    {
        name: 'Create table with vector column',
        description: 'Documents with a 384-dimension embedding',
        sql: `-- A table for semantic search. F32_BLOB(n) stores n float32 values.
CREATE TABLE documents (
  id INTEGER PRIMARY KEY,
  title TEXT NOT NULL,
  body TEXT,
  metadata JSON,
  embedding F32_BLOB(384),
  created_at DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);`,
    },
    {
        name: 'Vector similarity search',
        description: 'Nearest rows by cosine distance',
        sql: `-- Replace the vector with your query embedding (same dimensions as the column).
SELECT id, title,
       vector_distance_cos(embedding, vector32('[0.12, -0.03, 0.27, ...]')) AS distance
FROM documents
WHERE embedding IS NOT NULL
ORDER BY distance
LIMIT 5;`,
    },
    {
        name: 'Insert sample rows',
        description: 'A todos table with a few rows',
        sql: `CREATE TABLE IF NOT EXISTS todos (
  id INTEGER PRIMARY KEY,
  title TEXT NOT NULL,
  done BOOLEAN NOT NULL DEFAULT 0,
  created_at DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

INSERT INTO todos (title, done) VALUES
  ('Create a project', 1),
  ('Connect an agent over MCP', 0),
  ('Write a Go hook', 0)
RETURNING *;`,
    },
    {
        name: 'Count rows per table',
        description: 'Row counts for every user table',
        sql: `-- Lists user tables; run the generated SELECT to count each one.
SELECT name,
       'SELECT ''' || name || ''' AS tbl, COUNT(*) AS n FROM "' || name || '"' AS count_query
FROM sqlite_schema
WHERE type = 'table'
  AND name NOT LIKE 'sqlite_%'
  AND name NOT LIKE '_tp_%'
ORDER BY name;`,
    },
    {
        name: 'JSON extraction',
        description: 'Query fields inside a JSON column',
        sql: `SELECT id,
       json_extract(metadata, '$.author') AS author,
       json_extract(metadata, '$.tags[0]') AS first_tag
FROM documents
WHERE json_extract(metadata, '$.published') = 1
LIMIT 20;`,
    },
    {
        name: 'Recent changes',
        description: 'Rows created in the last 24 hours',
        sql: `SELECT *
FROM todos
WHERE created_at >= strftime('%Y-%m-%dT%H:%M:%fZ', 'now', '-1 day')
ORDER BY created_at DESC
LIMIT 50;`,
    },
    {
        name: 'Create index',
        description: 'Speed up filters and sorting',
        sql: `CREATE INDEX IF NOT EXISTS todos_done_created_at_idx
  ON todos (done, created_at DESC);`,
    },
    {
        name: 'Upsert with ON CONFLICT',
        description: 'Insert or update by a unique key',
        sql: `CREATE TABLE IF NOT EXISTS settings (
  key TEXT PRIMARY KEY,
  value JSON NOT NULL
);

INSERT INTO settings (key, value) VALUES ('theme', '"dark"')
ON CONFLICT (key) DO UPDATE SET value = excluded.value
RETURNING *;`,
    },
    {
        name: 'Transaction',
        description: 'Several writes that succeed or fail together',
        sql: `BEGIN;

UPDATE todos SET done = 1 WHERE id = 1;
INSERT INTO todos (title) VALUES ('Follow-up task');

COMMIT;`,
    },
];
