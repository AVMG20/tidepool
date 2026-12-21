package tursodb

import (
	"context"
	"database/sql"
	"strings"
)

// Raw SQL can rename and drop tables and columns behind the data plane's
// back. Run keeps _tp_column_meta in step: renames are parsed from each
// ALTER TABLE statement and applied right after it, on the same connection
// (so they commit or roll back with the statement's transaction), and once
// the SQL has run, meta rows of tables and columns that no longer exist are
// removed. Removing them only at the end means the usual "create a new
// table, copy, drop the old one, rename the new one" rebuild keeps the
// flags of columns that survive it.

// TableRenameHook is told when a table is renamed, so references to it
// outside the project database (function hooks, webhook filters) follow.
type TableRenameHook func(ctx context.Context, ref, from, to string)

// OnTableRename registers a hook that runs after a table is renamed through
// RenameTable or raw SQL. Register hooks at startup.
func (m *Manager) OnTableRename(h TableRenameHook) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.renameHooks = append(m.renameHooks, h)
}

func (m *Manager) tableRenamed(ctx context.Context, ref, from, to string) {
	m.mu.Lock()
	hooks := append([]TableRenameHook(nil), m.renameHooks...)
	m.mu.Unlock()
	for _, h := range hooks {
		h(context.WithoutCancel(ctx), ref, from, to)
	}
}

// rename is a parsed ALTER TABLE ... RENAME: of a table when column is
// empty, otherwise of one of its columns.
type rename struct {
	table, column, to string
}

// parseRename recognises ALTER TABLE t RENAME TO u and ALTER TABLE t RENAME
// [COLUMN] a TO b, with bare or quoted names.
func parseRename(stmt string) (rename, bool) {
	t := sqlTokens(stmt)
	if !t.keyword(0, "ALTER") || !t.keyword(1, "TABLE") {
		return rename{}, false
	}
	i := 2
	table, ok := t.ident(i)
	if !ok {
		return rename{}, false
	}
	if t.punct(i+1, ".") { // schema.table
		if table, ok = t.ident(i + 2); !ok {
			return rename{}, false
		}
		i += 2
	}
	i++
	if !t.keyword(i, "RENAME") {
		return rename{}, false
	}
	i++
	if t.keyword(i, "TO") {
		to, ok := t.ident(i + 1)
		return rename{table: table, to: to}, ok && len(t) == i+2
	}
	if t.keyword(i, "COLUMN") {
		i++
	}
	column, ok := t.ident(i)
	if !ok || !t.keyword(i+1, "TO") {
		return rename{}, false
	}
	to, ok := t.ident(i + 2)
	return rename{table: table, column: column, to: to}, ok && len(t) == i+3
}

// syncRename moves the meta rows of a renamed table or column.
func syncRename(ctx context.Context, conn *sql.Conn, r rename) error {
	if ok, err := hasMeta(ctx, conn); !ok || err != nil {
		return err
	}
	if r.column == "" {
		// Rows left under the new name belong to a table dropped earlier,
		// maybe in the same SQL; the renamed table's own rows win.
		if !strings.EqualFold(r.table, r.to) {
			if _, err := conn.ExecContext(ctx, "DELETE FROM "+metaTable+" WHERE lower(table_name) = lower(?) AND column_name IN (SELECT column_name FROM "+metaTable+" WHERE lower(table_name) = lower(?))", r.to, r.table); err != nil {
				return err
			}
		}
		_, err := conn.ExecContext(ctx, "UPDATE "+metaTable+" SET table_name = ? WHERE lower(table_name) = lower(?)", r.to, r.table)
		return err
	}
	if !strings.EqualFold(r.column, r.to) {
		if _, err := conn.ExecContext(ctx, "DELETE FROM "+metaTable+" WHERE lower(table_name) = lower(?) AND lower(column_name) = lower(?)", r.table, r.to); err != nil {
			return err
		}
	}
	_, err := conn.ExecContext(ctx, "UPDATE "+metaTable+" SET column_name = ? WHERE lower(table_name) = lower(?) AND lower(column_name) = lower(?)", r.to, r.table, r.column)
	return err
}

// pruneMeta removes the meta rows of tables and columns that no longer
// exist.
func pruneMeta(ctx context.Context, conn *sql.Conn) error {
	if ok, err := hasMeta(ctx, conn); !ok || err != nil {
		return err
	}
	rows, err := conn.QueryContext(ctx, "SELECT table_name, column_name FROM "+metaTable)
	if err != nil {
		return err
	}
	meta := map[string][]string{}
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			rows.Close()
			return err
		}
		meta[table] = append(meta[table], column)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for table, columns := range meta {
		existing, err := columnNames(ctx, conn, table)
		if err != nil {
			return err
		}
		for _, column := range columns {
			if existing[column] {
				continue
			}
			if _, err := conn.ExecContext(ctx, "DELETE FROM "+metaTable+" WHERE table_name = ? AND column_name = ?", table, column); err != nil {
				return err
			}
		}
	}
	return nil
}

func columnNames(ctx context.Context, conn *sql.Conn, table string) (map[string]bool, error) {
	var kind string
	err := conn.QueryRowContext(ctx, "SELECT type FROM sqlite_schema WHERE name = ? AND type = 'table'", table).Scan(&kind)
	if err == sql.ErrNoRows {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := conn.QueryContext(ctx, "SELECT name FROM pragma_table_info(?)", table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names[name] = true
	}
	return names, rows.Err()
}

func hasMeta(ctx context.Context, conn *sql.Conn) (bool, error) {
	var n int
	err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_schema WHERE type = 'table' AND name = ?", metaTable).Scan(&n)
	return n > 0, err
}

// token is a word, a quoted identifier or string (dequoted, quoted set), or
// a single punctuation character of a statement. Comments are skipped.
type token struct {
	text   string
	quoted bool
}

type tokens []token

func (t tokens) keyword(i int, word string) bool {
	return i < len(t) && !t[i].quoted && strings.EqualFold(t[i].text, word)
}

func (t tokens) punct(i int, p string) bool {
	return i < len(t) && !t[i].quoted && t[i].text == p
}

func (t tokens) ident(i int) (string, bool) {
	if i >= len(t) || t[i].text == "" {
		return "", false
	}
	if !t[i].quoted && !isWordChar(t[i].text[0]) {
		return "", false
	}
	return t[i].text, true
}

func sqlTokens(stmt string) tokens {
	var out tokens
	for i := 0; i < len(stmt); {
		c := stmt[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == ';':
			i++
		case strings.HasPrefix(stmt[i:], "--"):
			j := strings.IndexByte(stmt[i:], '\n')
			if j < 0 {
				return out
			}
			i += j
		case strings.HasPrefix(stmt[i:], "/*"):
			j := strings.Index(stmt[i+2:], "*/")
			if j < 0 {
				return out
			}
			i += j + 4
		case c == '"' || c == '`' || c == '\'':
			var b strings.Builder
			j := i + 1
			for j < len(stmt) {
				if stmt[j] == c {
					if j+1 < len(stmt) && stmt[j+1] == c {
						b.WriteByte(c)
						j += 2
						continue
					}
					break
				}
				b.WriteByte(stmt[j])
				j++
			}
			out = append(out, token{text: b.String(), quoted: true})
			i = j + 1
		case c == '[':
			j := strings.IndexByte(stmt[i:], ']')
			if j < 0 {
				return out
			}
			out = append(out, token{text: stmt[i+1 : i+j], quoted: true})
			i += j + 1
		case isWordChar(c) || c >= 0x80:
			j := i
			for j < len(stmt) && (isWordChar(stmt[j]) || stmt[j] >= 0x80 || stmt[j] == '$') {
				j++
			}
			out = append(out, token{text: stmt[i:j]})
			i = j
		default:
			out = append(out, token{text: string(c)})
			i++
		}
	}
	return out
}
