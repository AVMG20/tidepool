package tursodb

import (
	"context"
	"database/sql"
	"fmt"

	turso "turso.tech/database/tursogo"
)

const metaColumns = "table_name, column_name, hidden, read_only, owner, system, rules, auto"

// Blank writes a new database to path with this one's tables, column
// settings, indexes, views and triggers, and none of its rows. The file can
// be copied, and opens in a Manager like any project database.
func (d *DB) Blank(ctx context.Context, path string) error {
	if err := d.ensureMeta(ctx); err != nil {
		return err
	}
	stmts, err := d.schemaSQL(ctx)
	if err != nil {
		return err
	}
	meta, err := d.metaRows(ctx)
	if err != nil {
		return err
	}

	connector, err := turso.NewConnector(path)
	if err != nil {
		return err
	}
	pool := sql.OpenDB(connector)
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	tx, err := pool.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stmt := range stmts {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("copy the schema of %s: %w", d.Ref, err)
		}
	}
	for _, row := range meta {
		if _, err := tx.ExecContext(ctx, "INSERT INTO "+metaTable+" ("+metaColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?)", row...); err != nil {
			return fmt.Errorf("copy the column settings of %s: %w", d.Ref, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if err := pool.Close(); err != nil {
		return err
	}
	return makePlain(ctx, path)
}

// schemaSQL returns the CREATE statements of the database, tables first.
func (d *DB) schemaSQL(ctx context.Context) ([]string, error) {
	rows, err := d.SQL.QueryContext(ctx, "SELECT name, sql FROM sqlite_schema WHERE sql IS NOT NULL "+
		"ORDER BY CASE type WHEN 'table' THEN 0 WHEN 'index' THEN 1 WHEN 'view' THEN 2 ELSE 3 END")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name, stmt string
		if err := rows.Scan(&name, &stmt); err != nil {
			return nil, err
		}
		if !IsInternal(name) || name == metaTable {
			out = append(out, stmt)
		}
	}
	return out, rows.Err()
}

func (d *DB) metaRows(ctx context.Context) ([][]any, error) {
	rows, err := d.SQL.QueryContext(ctx, "SELECT "+metaColumns+" FROM "+metaTable)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][]any
	for rows.Next() {
		var table, column, rules, auto string
		var hidden, readOnly, owner, system bool
		if err := rows.Scan(&table, &column, &hidden, &readOnly, &owner, &system, &rules, &auto); err != nil {
			return nil, err
		}
		out = append(out, []any{table, column, hidden, readOnly, owner, system, rules, auto})
	}
	return out, rows.Err()
}
