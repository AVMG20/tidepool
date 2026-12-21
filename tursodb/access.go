package tursodb

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
)

// Column access flags are Tidepool's field-level rules for clients (anon
// keys and end users): a hidden column is never shown to them, and a
// read-only column can't be set by them, only by hooks and the service role.
// They live, with each column's validation rules, in the project database's
// internal _tp_column_meta table.

const metaTable = "_tp_column_meta"

// ReadOnlyError is returned when a client sets a read-only column or the
// owner column.
type ReadOnlyError struct {
	Column string
	Owner  bool
	System bool
}

func (e *ReadOnlyError) Error() string {
	if e.System {
		return fmt.Sprintf("column %s is kept in sync by Tidepool Auth; nobody can set it", e.Column)
	}
	if e.Owner {
		return fmt.Sprintf("column %s is the owner column; it is set to the signed-in user", e.Column)
	}
	return fmt.Sprintf("column %s is read-only; it is set by hooks or the service role", e.Column)
}

// IsClient reports whether the actor is an app's client (the anon key or an
// end user) rather than a trusted server-side caller.
func (a Actor) IsClient() bool {
	return a.Role == "anon" || a.Role == "authenticated"
}

// SetColumnAccess changes a column's hidden and read-only flags; nil leaves
// a flag as it is.
func (d *DB) SetColumnAccess(ctx context.Context, table, column string, hidden, readOnly *bool) (*Table, error) {
	return d.setMeta(ctx, table, column, func(c *Column) error {
		if hidden != nil {
			c.Hidden = *hidden
		}
		if readOnly != nil {
			c.ReadOnly = *readOnly
		}
		return nil
	})
}

// SetColumnOwner makes column the table's owner column, or stops it being
// one. A table has at most one owner column, of type text or uuid.
func (d *DB) SetColumnOwner(ctx context.Context, table, column string, owner bool) (*Table, error) {
	return d.setMeta(ctx, table, column, func(c *Column) error {
		c.Owner = owner
		return nil
	})
}

// SetColumnRules replaces a column's validation rules (see Rules).
func (d *DB) SetColumnRules(ctx context.Context, table, column string, rules []string) (*Table, error) {
	return d.setMeta(ctx, table, column, func(c *Column) error {
		if err := CheckRules(rules); err != nil {
			return err
		}
		c.Rules = rules
		return nil
	})
}

func (d *DB) setMeta(ctx context.Context, table, column string, change func(c *Column) error) (*Table, error) {
	t, err := d.Schema(ctx, table)
	if err != nil {
		return nil, err
	}
	c := t.Column(column)
	if c == nil {
		return nil, fmt.Errorf("%w: column %q does not exist on %s", ErrNotFound, column, table)
	}
	before := c.Def()
	if err := change(c); err != nil {
		return nil, err
	}
	if err := lockedMeta(t, before, c.Def()); err != nil {
		return nil, err
	}
	if err := checkOwner(table, t.defs()); err != nil {
		return nil, err
	}
	if err := d.saveMeta(ctx, table, c.Def()); err != nil {
		return nil, err
	}
	d.schemaChanged(table)
	return d.Table(ctx, table)
}

// saveMeta stores what a column definition keeps beside the table: its
// access flags, rules and automatic timestamp.
func (d *DB) saveMeta(ctx context.Context, table string, def ColumnDef) error {
	if err := d.ensureMeta(ctx); err != nil {
		return err
	}
	auto := def.auto()
	if !def.Hidden && !def.ReadOnly && !def.Owner && !def.System && len(def.Rules) == 0 && auto == "" {
		_, err := d.SQL.ExecContext(ctx, "DELETE FROM "+metaTable+" WHERE table_name = ? AND column_name = ?", table, def.Name)
		return err
	}
	encoded, _ := json.Marshal(def.Rules)
	if len(def.Rules) == 0 {
		encoded = []byte("[]")
	}
	_, err := d.SQL.ExecContext(ctx, "INSERT INTO "+metaTable+" (table_name, column_name, hidden, read_only, owner, system, rules, auto) VALUES (?, ?, ?, ?, ?, ?, ?, ?) "+
		"ON CONFLICT (table_name, column_name) DO UPDATE SET hidden = excluded.hidden, read_only = excluded.read_only, owner = excluded.owner, system = excluded.system, rules = excluded.rules, auto = excluded.auto",
		table, def.Name, def.Hidden, def.ReadOnly, def.Owner, def.System, string(encoded), string(auto))
	return err
}

// applyMeta stores the flags, rules and automatic timestamps of column
// definitions.
func (d *DB) applyMeta(ctx context.Context, table string, defs ...ColumnDef) error {
	for _, def := range defs {
		if err := d.saveMeta(ctx, table, def); err != nil {
			return err
		}
	}
	return nil
}

func (d *DB) renameMeta(ctx context.Context, table, column, newTable, newColumn string) error {
	if err := d.ensureMeta(ctx); err != nil {
		return err
	}
	if column == "" {
		_, err := d.SQL.ExecContext(ctx, "UPDATE "+metaTable+" SET table_name = ? WHERE table_name = ?", newTable, table)
		return err
	}
	_, err := d.SQL.ExecContext(ctx, "UPDATE "+metaTable+" SET column_name = ? WHERE table_name = ? AND column_name = ?", newColumn, table, column)
	return err
}

func (d *DB) forgetMeta(ctx context.Context, table, column string) error {
	if err := d.ensureMeta(ctx); err != nil {
		return err
	}
	if column == "" {
		_, err := d.SQL.ExecContext(ctx, "DELETE FROM "+metaTable+" WHERE table_name = ?", table)
		return err
	}
	_, err := d.SQL.ExecContext(ctx, "DELETE FROM "+metaTable+" WHERE table_name = ? AND column_name = ?", table, column)
	return err
}

func (d *DB) loadMeta(ctx context.Context, t *Table) error {
	if err := d.ensureMeta(ctx); err != nil {
		return err
	}
	rows, err := d.SQL.QueryContext(ctx, "SELECT column_name, hidden, read_only, owner, system, rules, auto FROM "+metaTable+" WHERE table_name = ?", t.Name)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name, rules, auto string
		var hidden, readOnly, owner, system bool
		if err := rows.Scan(&name, &hidden, &readOnly, &owner, &system, &rules, &auto); err != nil {
			return err
		}
		if c := t.Column(name); c != nil {
			c.Hidden, c.ReadOnly, c.Owner, c.System, c.Auto = hidden, readOnly, owner, system, Auto(auto)
			json.Unmarshal([]byte(rules), &c.Rules)
		}
	}
	return rows.Err()
}

func (d *DB) ensureMeta(ctx context.Context) error {
	d.metaMu.Lock()
	defer d.metaMu.Unlock()
	if d.metaReady {
		return nil
	}
	_, err := d.SQL.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS "+metaTable+` (
  table_name TEXT NOT NULL,
  column_name TEXT NOT NULL,
  hidden INTEGER NOT NULL DEFAULT 0,
  read_only INTEGER NOT NULL DEFAULT 0,
  owner INTEGER NOT NULL DEFAULT 0,
  system INTEGER NOT NULL DEFAULT 0,
  rules TEXT NOT NULL DEFAULT '[]',
  auto TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (table_name, column_name)
)`)
	if err != nil {
		return fmt.Errorf("create %s: %w", metaTable, err)
	}
	// Databases made before rules, automatic timestamps, owner and system
	// columns existed lack their columns.
	for column, ddl := range map[string]string{"rules": "rules TEXT NOT NULL DEFAULT '[]'", "auto": "auto TEXT NOT NULL DEFAULT ''", "owner": "owner INTEGER NOT NULL DEFAULT 0", "system": "system INTEGER NOT NULL DEFAULT 0"} {
		var n int
		if err := d.SQL.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info('"+metaTable+"') WHERE name = ?", column).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			if _, err := d.SQL.ExecContext(ctx, "ALTER TABLE "+metaTable+" ADD COLUMN "+ddl); err != nil {
				return fmt.Errorf("add %s to %s: %w", column, metaTable, err)
			}
		}
	}
	d.metaReady = true
	return nil
}

// HiddenColumns names the table's hidden columns.
func (t *Table) HiddenColumns() []string {
	var out []string
	for _, c := range t.Columns {
		if c.Hidden {
			out = append(out, c.Name)
		}
	}
	return out
}

// ForClients is the table as clients see it: without its hidden columns,
// the indexes that name them, or the CREATE statement that lists them. Its
// row count is left out too, as it includes rows they may not read.
func (t Table) ForClients() Table {
	t.RowCount = 0
	hidden := t.HiddenColumns()
	if len(hidden) == 0 {
		return t
	}
	cols := make([]Column, 0, len(t.Columns))
	for _, c := range t.Columns {
		if !c.Hidden {
			cols = append(cols, c)
		}
	}
	indexes := make([]Index, 0, len(t.Indexes))
	for _, ix := range t.Indexes {
		if !slices.ContainsFunc(ix.Columns, func(c string) bool { return slices.Contains(hidden, c) }) {
			indexes = append(indexes, ix)
		}
	}
	t.Columns, t.Indexes, t.SQL = cols, indexes, ""
	return t
}

// visible checks that a column exists for the actor: clients can't select,
// filter or order on hidden columns, which look to them as if they don't
// exist.
func visible(t *Table, actor Actor, column string) error {
	if c := t.Column(column); c == nil || (c.Hidden && actor.IsClient()) {
		return fmt.Errorf("%w: column %q does not exist on %s%s", ErrInvalid, column, t.Name, suggest(column, t.columnNames(actor), "columns"))
	}
	return nil
}

// shown returns the records as the actor may see them.
func shown(t *Table, actor Actor, records []map[string]any) []map[string]any {
	if !actor.IsClient() {
		return records
	}
	return Strip(records, t.HiddenColumns())
}

// writable checks that nobody but Tidepool Auth sets system columns, and
// that a client doesn't set read-only columns or the owner column.
func writable(t *Table, actor Actor, rec map[string]any) error {
	if err := systemWrite(t, actor, rec); err != nil {
		return err
	}
	if !actor.IsClient() {
		return nil
	}
	for _, c := range t.Columns {
		if _, ok := rec[c.Name]; ok && (c.ReadOnly || c.Owner) {
			return &ReadOnlyError{Column: c.Name, Owner: c.Owner}
		}
	}
	return nil
}

// Strip returns copies of records without the hidden columns, for clients.
func Strip(records []map[string]any, hidden []string) []map[string]any {
	if len(hidden) == 0 {
		return records
	}
	out := make([]map[string]any, len(records))
	for i, rec := range records {
		out[i] = StripRecord(rec, hidden)
	}
	return out
}

// StripRecord returns a copy of rec without the hidden columns; nil stays nil.
func StripRecord(rec map[string]any, hidden []string) map[string]any {
	if rec == nil || len(hidden) == 0 {
		return rec
	}
	out := make(map[string]any, len(rec))
	for k, v := range rec {
		if !slices.Contains(hidden, k) {
			out[k] = v
		}
	}
	return out
}
