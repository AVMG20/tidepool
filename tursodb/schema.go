package tursodb

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

type Column struct {
	Name       string     `json:"name"`
	Type       string     `json:"type"`
	Kind       Kind       `json:"kind"`
	Dimensions int        `json:"dimensions,omitempty"`
	NotNull    bool       `json:"not_null"`
	Default    *string    `json:"default"`
	PrimaryKey bool       `json:"primary_key"`
	Unique     bool       `json:"unique"`
	References *Reference `json:"references"`
	Hidden     bool       `json:"hidden"`           // never shown to clients
	ReadOnly   bool       `json:"read_only"`        // clients can't set it; hooks and the service role can
	Owner      bool       `json:"owner"`            // the end user a row belongs to: set on client inserts, scopes client reads and writes
	Rules      []string   `json:"rules"`            // validation rules for every data-plane write, see Rules
	Auto       Auto       `json:"auto"`             // created or updated: set by Tidepool, see Auto
	System     bool       `json:"system"`           // kept in sync by Tidepool Auth: locked, see HasSystemColumns
	Secret     bool       `json:"secret,omitempty"` // of a system table: reads as SecretMask
}

type Reference struct {
	Table    string `json:"table"`
	Column   string `json:"column"`
	OnDelete string `json:"on_delete,omitempty"`

	composite bool // one column of a key with more
}

type Index struct {
	Name    string   `json:"name"`
	Unique  bool     `json:"unique"`
	Columns []string `json:"columns"`
	Origin  string   `json:"origin"` // c = CREATE INDEX, u = UNIQUE constraint, pk = primary key

	partial bool // only covers the rows its WHERE matches
}

type Table struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"` // table or view
	Columns  []Column `json:"columns"`
	Indexes  []Index  `json:"indexes"`
	RowCount int64    `json:"row_count"`
	SQL      string   `json:"sql"`
	System   bool     `json:"system,omitempty"` // one of Tidepool's own tables, see SystemTables
	About    string   `json:"about,omitempty"`  // what a system table holds
}

func (t *Table) Column(name string) *Column {
	for i := range t.Columns {
		if t.Columns[i].Name == name {
			return &t.Columns[i]
		}
	}
	return nil
}

// PrimaryKey returns the primary key column names in declaration order.
func (t *Table) PrimaryKey() []string {
	var pk []string
	for _, c := range t.Columns {
		if c.PrimaryKey {
			pk = append(pk, c.Name)
		}
	}
	return pk
}

// Tables lists user tables and views with columns, indexes and row counts.
func (d *DB) Tables(ctx context.Context) ([]Table, error) {
	rows, err := d.SQL.QueryContext(ctx, "SELECT name, type, COALESCE(sql, '') FROM sqlite_schema WHERE type IN ('table', 'view') ORDER BY name")
	if err != nil {
		return nil, err
	}

	var tables []Table
	for rows.Next() {
		var t Table
		if err := rows.Scan(&t.Name, &t.Type, &t.SQL); err != nil {
			rows.Close()
			return nil, err
		}
		if !IsInternal(t.Name) {
			tables = append(tables, t)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range tables {
		if err := d.describe(ctx, &tables[i]); err != nil {
			return nil, err
		}
		if err := d.countRows(ctx, &tables[i]); err != nil {
			return nil, err
		}
	}

	return tables, nil
}

// TableNames lists the names of user tables and views, without describing
// them.
func (d *DB) TableNames(ctx context.Context) ([]string, error) {
	rows, err := d.SQL.QueryContext(ctx, "SELECT name FROM sqlite_schema WHERE type IN ('table', 'view') ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		if !IsInternal(name) {
			names = append(names, name)
		}
	}
	return names, rows.Err()
}

// Table describes one table or view with its row count, or returns ErrNotFound.
func (d *DB) Table(ctx context.Context, name string) (*Table, error) {
	t, err := d.Schema(ctx, name)
	if err != nil {
		return nil, err
	}
	return t, d.countRows(ctx, t)
}

// Schema is Table without the row count, which reads the whole table.
func (d *DB) Schema(ctx context.Context, name string) (*Table, error) {
	return d.schema(ctx, name, false)
}

// schema is Schema, which also finds the system tables if system is set.
func (d *DB) schema(ctx context.Context, name string, system bool) (*Table, error) {
	t := Table{Name: name}
	err := d.SQL.QueryRowContext(ctx, "SELECT name, type, COALESCE(sql, '') FROM sqlite_schema WHERE type IN ('table', 'view') AND name = ?", name).Scan(&t.Name, &t.Type, &t.SQL)
	if err == sql.ErrNoRows || (err == nil && IsInternal(t.Name) && !(system && IsSystemTable(t.Name))) {
		names, _ := d.TableNames(ctx)
		return nil, fmt.Errorf("%w: table %q does not exist%s", ErrNotFound, name, suggest(name, names, "tables"))
	}
	if err != nil {
		return nil, err
	}
	if err := d.describe(ctx, &t); err != nil {
		return nil, err
	}
	if IsInternal(t.Name) {
		describeSystem(&t)
	}
	return &t, nil
}

func (d *DB) describe(ctx context.Context, t *Table) error {
	t.Indexes = []Index{}
	cols, err := d.SQL.QueryContext(ctx, `SELECT name, type, "notnull", dflt_value, pk FROM pragma_table_info(?) ORDER BY cid`, t.Name)
	if err != nil {
		return err
	}
	for cols.Next() {
		var c Column
		var notNull, pk int64
		var dflt sql.NullString
		if err := cols.Scan(&c.Name, &c.Type, &notNull, &dflt, &pk); err != nil {
			cols.Close()
			return err
		}
		c.Kind, c.Dimensions = KindOf(c.Type)
		if strings.EqualFold(c.Type, "F32_BLOB") {
			c.Kind, c.Dimensions = KindVector, vectorDims(t.SQL, c.Name)
			c.Type = fmt.Sprintf("F32_BLOB(%d)", c.Dimensions)
		}
		c.NotNull = notNull != 0
		c.PrimaryKey = pk != 0
		c.Rules = []string{}
		if dflt.Valid {
			v := dflt.String
			c.Default = &v
		}
		t.Columns = append(t.Columns, c)
	}
	cols.Close()
	if err := d.loadMeta(ctx, t); err != nil {
		return err
	}

	if t.Type == "view" {
		return nil
	}

	keys := map[int64]*Reference{}
	fks, err := d.SQL.QueryContext(ctx, `SELECT id, "table", "from", COALESCE("to", ''), on_delete FROM pragma_foreign_key_list(?)`, t.Name)
	if err != nil {
		return err
	}
	for fks.Next() {
		var id int64
		var ref Reference
		var from string
		if err := fks.Scan(&id, &ref.Table, &from, &ref.Column, &ref.OnDelete); err != nil {
			fks.Close()
			return err
		}
		if first := keys[id]; first != nil {
			first.composite, ref.composite = true, true
		} else {
			keys[id] = &ref
		}
		// A column may be in several keys; the one with only that column says
		// the most about it.
		if c := t.Column(from); c != nil && (c.References == nil || c.References.composite) {
			c.References = &ref
		}
	}
	fks.Close()

	idx, err := d.SQL.QueryContext(ctx, `SELECT name, "unique", origin, partial FROM pragma_index_list(?)`, t.Name)
	if err != nil {
		return err
	}
	for idx.Next() {
		var ix Index
		var unique, partial int64
		if err := idx.Scan(&ix.Name, &unique, &ix.Origin, &partial); err != nil {
			idx.Close()
			return err
		}
		ix.Unique, ix.partial = unique != 0, partial != 0
		t.Indexes = append(t.Indexes, ix)
	}
	idx.Close()

	for i := range t.Indexes {
		ic, err := d.SQL.QueryContext(ctx, `SELECT COALESCE(name, '') FROM pragma_index_info(?) ORDER BY seqno`, t.Indexes[i].Name)
		if err != nil {
			return err
		}
		for ic.Next() {
			var n string
			if err := ic.Scan(&n); err != nil {
				ic.Close()
				return err
			}
			t.Indexes[i].Columns = append(t.Indexes[i].Columns, n)
		}
		ic.Close()
		if ix := t.Indexes[i]; ix.Unique && ix.Origin == "u" && len(ix.Columns) == 1 {
			if c := t.Column(ix.Columns[0]); c != nil {
				c.Unique = true
			}
		}
	}
	sort.Slice(t.Indexes, func(a, b int) bool { return t.Indexes[a].Name < t.Indexes[b].Name })

	return nil
}

func (d *DB) countRows(ctx context.Context, t *Table) error {
	return d.SQL.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+quote(t.Name)).Scan(&t.RowCount)
}

// ColumnDef describes a column to create or change.
type ColumnDef struct {
	Name       string     `json:"name"`
	Type       Kind       `json:"type"`
	Dimensions int        `json:"dimensions,omitempty"`
	NotNull    bool       `json:"not_null,omitempty"`
	Default    *string    `json:"default,omitempty"`
	PrimaryKey bool       `json:"primary_key,omitempty"`
	Unique     bool       `json:"unique,omitempty"`
	References *Reference `json:"references,omitempty"`
	Hidden     bool       `json:"hidden,omitempty"`
	ReadOnly   bool       `json:"read_only,omitempty"`
	Owner      bool       `json:"owner,omitempty"`
	Rules      []string   `json:"rules,omitempty"`

	// System marks a column Tidepool Auth keeps in sync. Only Tidepool
	// itself creates them, so it never comes from JSON.
	System bool `json:"-"`
}

// UnmarshalJSON also takes a number or a boolean as the default, the way
// agents and JSON clients naturally write {"default": 0}.
func (c *ColumnDef) UnmarshalJSON(b []byte) error {
	type plain ColumnDef
	aux := struct {
		*plain
		Default json.RawMessage `json:"default"`
	}{plain: (*plain)(c)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	raw := strings.TrimSpace(string(aux.Default))
	switch {
	case raw == "":
	case raw == "null":
		c.Default = nil
	case raw[0] == '"':
		var v string
		if err := json.Unmarshal(aux.Default, &v); err != nil {
			return err
		}
		c.Default = &v
	case raw == "true" || raw == "false" || isNumber(raw):
		c.Default = &raw
	default:
		return fmt.Errorf("%w: the default of column %s must be a string, a number or a boolean", ErrInvalid, c.Name)
	}
	return nil
}

// CreateTable creates a table. Without a primary key column, an `id`
// primary key of def.IDType is added. Timestamps adds created_at and updated_at.
type TableDef struct {
	Name       string      `json:"name"`
	Columns    []ColumnDef `json:"columns"`
	Timestamps bool        `json:"timestamps"`

	// IDType is the type of the `id` primary key added when no column is
	// the primary key: "integer" (the default, auto-increment) or "uuid"
	// (a time-ordered UUIDv7 string generated on insert).
	IDType string `json:"id_type,omitempty"`
}

func (d *DB) CreateTable(ctx context.Context, def TableDef) (*Table, error) {
	if err := checkIdent("table", def.Name); err != nil {
		return nil, err
	}

	cols := def.Columns
	hasPK := false
	for _, c := range cols {
		hasPK = hasPK || c.PrimaryKey
	}
	switch strings.ToLower(def.IDType) {
	case "", "integer", "int":
		if !hasPK {
			cols = append([]ColumnDef{{Name: "id", Type: KindInteger, PrimaryKey: true}}, cols...)
		}
	case "uuid":
		if !hasPK {
			cols = append([]ColumnDef{{Name: "id", Type: KindUUID, PrimaryKey: true, NotNull: true}}, cols...)
		}
	default:
		return nil, fmt.Errorf("%w: id_type must be integer or uuid, not %q", ErrInvalid, def.IDType)
	}
	if def.Timestamps && !hasColumn(cols, "created_at") {
		created := "created()"
		cols = append(cols, ColumnDef{Name: "created_at", Type: KindDatetime, NotNull: true, Default: &created})
	}
	if def.Timestamps && !hasColumn(cols, "updated_at") {
		updated := "updated()"
		cols = append(cols, ColumnDef{Name: "updated_at", Type: KindDatetime, NotNull: true, Default: &updated})
	}
	for i := range cols {
		cols[i] = automatic(cols[i], "")
	}
	if err := checkOwner(def.Name, cols); err != nil {
		return nil, err
	}
	if err := d.checkReferences(ctx, def.Name, cols, cols); err != nil {
		return nil, err
	}

	ddl, err := createSQL(def.Name, cols)
	if err != nil {
		return nil, err
	}
	if _, err := d.SQL.ExecContext(ctx, ddl); err != nil {
		return nil, err
	}
	if err := d.applyMeta(ctx, def.Name, cols...); err != nil {
		return nil, err
	}

	d.schemaChanged(def.Name)
	return d.Table(ctx, def.Name)
}

func (d *DB) DropTable(ctx context.Context, name string) error {
	t, err := d.Schema(ctx, name)
	if err != nil {
		return err
	}
	if err := lockedTable(t, "dropped"); err != nil {
		return err
	}
	kind := "TABLE"
	if t.Type == "view" {
		kind = "VIEW"
	} else if refs, err := d.referencing(ctx, name); err != nil {
		return err
	} else if len(refs) > 0 {
		return fmt.Errorf("%w: %s is referenced by %s; drop or change those columns first", ErrInvalid, name, strings.Trim(fmt.Sprint(refs), "[]"))
	}
	if _, err := d.SQL.ExecContext(ctx, "DROP "+kind+" "+quote(name)); err != nil {
		return err
	}
	if err := d.forgetMeta(ctx, name, ""); err != nil {
		return err
	}
	d.schemaChanged(name)
	return nil
}

// checkReferences makes sure each foreign key of cols points at a column
// that exists and is a primary key or unique, since SQLite would otherwise
// refuse every write to the table ("foreign key mismatch"). own holds the
// table's columns, for references to itself.
func (d *DB) checkReferences(ctx context.Context, table string, cols, own []ColumnDef) error {
	for _, c := range cols {
		r := c.References
		if r == nil {
			continue
		}
		column := cmp.Or(r.Column, "id")
		if strings.EqualFold(r.Table, table) {
			if !slices.ContainsFunc(own, func(o ColumnDef) bool { return strings.EqualFold(o.Name, column) && (o.PrimaryKey || o.Unique) }) {
				return fmt.Errorf("%w: column %s references %s.%s, which must be the primary key or unique", ErrInvalid, c.Name, table, column)
			}
			continue
		}
		parent, err := d.Schema(ctx, r.Table)
		if errors.Is(err, ErrNotFound) {
			return fmt.Errorf("%w: column %s references %s, but %v; create it first", ErrInvalid, c.Name, r.Table, strings.TrimPrefix(err.Error(), ErrNotFound.Error()+": "))
		}
		if err != nil {
			return err
		}
		target := parent.Column(column)
		if target == nil {
			return fmt.Errorf("%w: column %s references %s.%s, which does not exist%s", ErrInvalid, c.Name, r.Table, column, suggest(column, parent.columnNames(Actor{}), "columns"))
		}
		if !target.PrimaryKey && !target.Unique && !uniqueIndex(parent, column) {
			return fmt.Errorf("%w: column %s references %s.%s, which must be the primary key or unique", ErrInvalid, c.Name, r.Table, column)
		}
	}
	return nil
}

func uniqueIndex(t *Table, column string) bool {
	for _, ix := range t.Indexes {
		if ix.Unique && !ix.partial && len(ix.Columns) == 1 && ix.Columns[0] == column {
			return true
		}
	}
	return false
}

func (t *Table) defs() []ColumnDef {
	defs := make([]ColumnDef, len(t.Columns))
	for i, c := range t.Columns {
		defs[i] = c.Def()
	}
	return defs
}

type tableColumn struct{ table, column string }

func (c tableColumn) String() string { return c.table + "." + c.column }

// referencing lists the other tables' columns with a foreign key to table.
func (d *DB) referencing(ctx context.Context, table string) ([]tableColumn, error) {
	names, err := d.TableNames(ctx)
	if err != nil {
		return nil, err
	}
	var out []tableColumn
	for _, name := range names {
		if name == table {
			continue
		}
		rows, err := d.SQL.QueryContext(ctx, `SELECT "table", "from" FROM pragma_foreign_key_list(?)`, name)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var to, from string
			if err := rows.Scan(&to, &from); err != nil {
				rows.Close()
				return nil, err
			}
			if strings.EqualFold(to, table) {
				out = append(out, tableColumn{name, from})
			}
		}
		rows.Close()
	}
	return out, nil
}

func (d *DB) RenameTable(ctx context.Context, from, to string) error {
	if err := checkIdent("table", to); err != nil {
		return err
	}
	t, err := d.Schema(ctx, from)
	if err != nil {
		return err
	}
	if err := lockedTable(t, "renamed"); err != nil {
		return err
	}
	if _, err := d.SQL.ExecContext(ctx, "ALTER TABLE "+quote(from)+" RENAME TO "+quote(to)); err != nil {
		return err
	}
	if err := d.renameMeta(ctx, from, "", to, ""); err != nil {
		return err
	}
	d.manager.tableRenamed(ctx, d.Ref, from, to)
	d.schemaChanged(to)
	return nil
}

func (d *DB) AddColumn(ctx context.Context, table string, col ColumnDef) (*Table, error) {
	t, err := d.Schema(ctx, table)
	if err != nil {
		return nil, err
	}
	col = automatic(col, "")
	if err := reservedColumn(t, col); err != nil {
		return nil, err
	}
	if err := checkOwner(table, append(t.defs(), col)); err != nil {
		return nil, err
	}
	if err := d.checkReferences(ctx, table, []ColumnDef{col}, append(t.defs(), col)); err != nil {
		return nil, err
	}
	// SQLite can only add a column with a constant default in place.
	if col.PrimaryKey || col.Unique || (col.Default != nil && strings.HasPrefix(DefaultSQL(col.Type, *col.Default), "(")) {
		if err := d.rebuild(ctx, table, func(defs []ColumnDef) []ColumnDef {
			return append(defs, col)
		}); err != nil {
			return nil, err
		}
	} else {
		sqlDef, err := columnSQL(col)
		if err != nil {
			return nil, err
		}
		if _, err := d.SQL.ExecContext(ctx, "ALTER TABLE "+quote(table)+" ADD COLUMN "+sqlDef); err != nil {
			return nil, err
		}
	}
	if err := d.applyMeta(ctx, table, col); err != nil {
		return nil, err
	}
	d.schemaChanged(table)
	return d.Table(ctx, table)
}

func (d *DB) RenameColumn(ctx context.Context, table, from, to string) (*Table, error) {
	if err := checkIdent("column", to); err != nil {
		return nil, err
	}
	t, err := d.Schema(ctx, table)
	if err != nil {
		return nil, err
	}
	if t.Column(from) == nil {
		return nil, fmt.Errorf("%w: column %q does not exist on %s", ErrNotFound, from, table)
	}
	if err := lockedColumn(t, t.Column(from), "renamed"); err != nil {
		return nil, err
	}
	if err := reservedColumn(t, ColumnDef{Name: to}); err != nil {
		return nil, err
	}
	if _, err := d.SQL.ExecContext(ctx, "ALTER TABLE "+quote(table)+" RENAME COLUMN "+quote(from)+" TO "+quote(to)); err != nil {
		return nil, err
	}
	if err := d.renameMeta(ctx, table, from, table, to); err != nil {
		return nil, err
	}
	d.schemaChanged(table)
	return d.Table(ctx, table)
}

func (d *DB) DropColumn(ctx context.Context, table, name string) (*Table, error) {
	t, err := d.Schema(ctx, table)
	if err != nil {
		return nil, err
	}
	c := t.Column(name)
	if c == nil {
		return nil, fmt.Errorf("%w: column %q does not exist on %s", ErrNotFound, name, table)
	}
	if err := lockedColumn(t, c, "dropped"); err != nil {
		return nil, err
	}
	if c.PrimaryKey || c.Unique || inIndex(t, name) {
		if err := d.rebuild(ctx, table, func(defs []ColumnDef) []ColumnDef {
			var out []ColumnDef
			for _, def := range defs {
				if def.Name != name {
					out = append(out, def)
				}
			}
			return out
		}); err != nil {
			return nil, err
		}
	} else if _, err := d.SQL.ExecContext(ctx, "ALTER TABLE "+quote(table)+" DROP COLUMN "+quote(name)); err != nil {
		return nil, err
	}
	if err := d.forgetMeta(ctx, table, name); err != nil {
		return nil, err
	}
	d.schemaChanged(table)
	return d.Table(ctx, table)
}

// AlterColumn changes a column's name, type, nullability, default, uniqueness
// or reference by rebuilding the table and copying its rows.
func (d *DB) AlterColumn(ctx context.Context, table, name string, col ColumnDef) (*Table, error) {
	t, err := d.Schema(ctx, table)
	if err != nil {
		return nil, err
	}
	current := t.Column(name)
	if current == nil {
		return nil, fmt.Errorf("%w: column %q does not exist on %s", ErrNotFound, name, table)
	}
	if err := lockedColumn(t, current, "changed"); err != nil {
		return nil, err
	}
	if col.Name == "" {
		col.Name = name
	}
	if col.Name != name {
		if err := reservedColumn(t, ColumnDef{Name: col.Name}); err != nil {
			return nil, err
		}
	}
	if col.Owner && !current.Owner {
		if err := reservedColumn(t, ColumnDef{Name: col.Name, Owner: true}); err != nil {
			return nil, err
		}
	}
	col = automatic(col, current.Auto)
	others := slices.DeleteFunc(t.defs(), func(def ColumnDef) bool { return def.Name == name })
	if err := checkOwner(table, append(others, col)); err != nil {
		return nil, err
	}
	if err := d.checkReferences(ctx, table, []ColumnDef{col}, append(t.defs(), col)); err != nil {
		return nil, err
	}
	// Renaming first lets SQLite rewrite the indexes and foreign keys that
	// mention the column, which the rebuild then recreates as they are.
	if col.Name != name {
		if _, err := d.RenameColumn(ctx, table, name, col.Name); err != nil {
			return nil, err
		}
	}
	err = d.rebuild(ctx, table, func(defs []ColumnDef) []ColumnDef {
		for i := range defs {
			if defs[i].Name == col.Name {
				defs[i] = col
			}
		}
		return defs
	})
	if err != nil {
		if col.Name != name {
			d.RenameColumn(ctx, table, col.Name, name)
		}
		return nil, err
	}
	if err := d.applyMeta(ctx, table, col); err != nil {
		return nil, err
	}
	return d.Table(ctx, table)
}

func (d *DB) CreateIndex(ctx context.Context, table, name string, columns []string, unique bool) (*Table, error) {
	t, err := d.Schema(ctx, table)
	if err != nil {
		return nil, err
	}
	if name == "" {
		name = table + "_" + strings.Join(columns, "_") + "_idx"
	}
	if err := checkIdent("index", name); err != nil {
		return nil, err
	}
	if len(columns) == 0 {
		return nil, fmt.Errorf("%w: an index needs at least one column", ErrInvalid)
	}
	quoted := make([]string, len(columns))
	for i, c := range columns {
		if t.Column(c) == nil {
			return nil, fmt.Errorf("%w: column %q does not exist on %s", ErrNotFound, c, table)
		}
		quoted[i] = quote(c)
	}
	kw := "INDEX"
	if unique {
		kw = "UNIQUE INDEX"
	}
	if _, err := d.SQL.ExecContext(ctx, "CREATE "+kw+" "+quote(name)+" ON "+quote(table)+" ("+strings.Join(quoted, ", ")+")"); err != nil {
		return nil, err
	}
	d.schemaChanged(table)
	return d.Table(ctx, table)
}

// DropIndex drops an index of a user table.
func (d *DB) DropIndex(ctx context.Context, name string) error {
	var table string
	err := d.SQL.QueryRowContext(ctx, "SELECT tbl_name FROM sqlite_schema WHERE type = 'index' AND name = ?", name).Scan(&table)
	if err == sql.ErrNoRows || (err == nil && (IsInternal(name) || IsInternal(table))) {
		return fmt.Errorf("%w: index %q does not exist", ErrNotFound, name)
	}
	if err != nil {
		return err
	}
	if _, err := d.SQL.ExecContext(ctx, "DROP INDEX "+quote(name)); err != nil {
		return err
	}
	d.schemaChanged("")
	return nil
}

func (d *DB) schemaChanged(table string) {
	d.manager.Bus.Publish(Change{Project: d.Ref, Table: table, Type: "SCHEMA", Source: "ddl"})
}

// rebuild recreates a table from changed column definitions, copying the
// rows of the columns that remain.
func (d *DB) rebuild(ctx context.Context, table string, change func([]ColumnDef) []ColumnDef) error {
	t, err := d.Schema(ctx, table)
	if err != nil {
		return err
	}
	if t.Type != "table" {
		return fmt.Errorf("%w: %s is a view", ErrInvalid, table)
	}
	if err := rebuildable(t); err != nil {
		return err
	}
	newDefs := change(t.defs())

	tmp := "_tp_rebuild_" + table
	ddl, err := createSQL(tmp, newDefs)
	if err != nil {
		return err
	}

	var into, from []string
	for _, nd := range newDefs {
		if t.Column(nd.Name) != nil {
			into = append(into, quote(nd.Name))
			from = append(from, quote(nd.Name))
		}
	}

	// Indexes on a dropped column go with it; the rest come back.
	gone := map[string]bool{}
	for _, ix := range t.Indexes {
		gone[ix.Name] = slices.ContainsFunc(ix.Columns, func(c string) bool { return c != "" && !hasColumn(newDefs, c) })
	}
	var attached []string
	rows, err := d.SQL.QueryContext(ctx, "SELECT name, sql FROM sqlite_schema WHERE type IN ('index', 'trigger') AND tbl_name = ? AND sql IS NOT NULL", table)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name, s string
		if err := rows.Scan(&name, &s); err != nil {
			return err
		}
		if !gone[name] {
			attached = append(attached, s)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}

	// Rebuild on a connection with foreign keys off, as SQLite prescribes:
	// dropping the old table must not cascade to (or be refused by) the
	// rows that reference it.
	conn, err := d.SQL.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return err
	}
	defer conn.ExecContext(context.WithoutCancel(ctx), "PRAGMA foreign_keys = ON")
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	steps := []string{ddl}
	if len(into) > 0 {
		steps = append(steps, "INSERT INTO "+quote(tmp)+" ("+strings.Join(into, ", ")+") SELECT "+strings.Join(from, ", ")+" FROM "+quote(table))
	}
	steps = append(steps, "DROP TABLE "+quote(table), "ALTER TABLE "+quote(tmp)+" RENAME TO "+quote(table))
	steps = append(steps, attached...)
	for i, s := range steps {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			if i == 1 && len(into) > 0 {
				return rowsDontFit(table, tmp, err)
			}
			return fmt.Errorf("rebuild %s: %w", table, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	d.schemaChanged(table)
	return nil
}

// rebuildable refuses tables made with SQL whose constraints a ColumnDef
// can't carry: a rebuild would silently drop them.
func rebuildable(t *Table) error {
	words := keywords(t.SQL)
	for _, w := range []string{"CHECK", "COLLATE", "GENERATED", "AUTOINCREMENT"} {
		if slices.Contains(words, w) {
			return fmt.Errorf("%w: this change rebuilds %s, which would lose its %s; make it in the SQL editor instead", ErrInvalid, t.Name, w)
		}
	}
	for _, ix := range t.Indexes {
		if ix.Origin == "u" && len(ix.Columns) > 1 {
			return fmt.Errorf("%w: this change rebuilds %s, which would lose its UNIQUE (%s); replace that with a unique index first", ErrInvalid, t.Name, strings.Join(ix.Columns, ", "))
		}
	}
	return nil
}

// vectorDims reads a vector column's dimensions from the table's CREATE
// statement, since pragma_table_info drops the "(n)" of F32_BLOB(n)...
func vectorDims(createSQL, column string) int {
	re := regexp.MustCompile(`(?i)[\s(,]["\x60\[]?` + regexp.QuoteMeta(column) + `["\x60\]]?\s+F32_BLOB\s*\(\s*(\d+)\s*\)`)
	m := re.FindStringSubmatch(createSQL)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// rowsDontFit explains a rebuild whose existing rows break the new
// definition, such as a NOT NULL column without a default.
func rowsDontFit(table, tmp string, err error) error {
	msg := strings.ReplaceAll(err.Error(), tmp, table)
	msg = strings.TrimPrefix(msg, "turso: ")
	hint := "change the existing rows first, or relax the new definition"
	switch {
	case strings.Contains(msg, "NOT NULL"):
		hint = "give the column a default, or add it without not_null, fill it in and then make it not_null"
	case strings.Contains(msg, "UNIQUE"):
		hint = "the existing rows have duplicate values; make them unique first"
	}
	return fmt.Errorf("%w: the existing rows of %s don't fit the new definition (%s): %s", ErrInvalid, table, msg, hint)
}

// Def is the column's definition as it stands, to change some of its fields
// with AlterColumn.
func (c Column) Def() ColumnDef {
	def := ColumnDef{Name: c.Name, Type: c.Kind, Dimensions: c.Dimensions, NotNull: c.NotNull, PrimaryKey: c.PrimaryKey, Unique: c.Unique, References: c.References, Hidden: c.Hidden, ReadOnly: c.ReadOnly, Owner: c.Owner, Rules: c.Rules, System: c.System}
	if c.Default != nil {
		// SQLite reports the default as written in the CREATE statement:
		// literals and parenthesized expressions round-trip as they are.
		raw := *c.Default
		if !oneExpression(raw) && !isNumber(raw) && !isQuoted(raw) && !strings.EqualFold(raw, "null") {
			raw = "(" + raw + ")"
		}
		def.Default = &raw
	}
	if c.Auto != "" {
		raw := string(c.Auto) + "()"
		def.Default = &raw
	}
	return def
}

func createSQL(name string, cols []ColumnDef) (string, error) {
	if len(cols) == 0 {
		return "", fmt.Errorf("%w: a table needs at least one column", ErrInvalid)
	}

	var pks []string
	for _, c := range cols {
		if c.PrimaryKey {
			pks = append(pks, quote(c.Name))
		}
	}

	parts := make([]string, 0, len(cols)+1)
	seen := map[string]bool{}
	for _, c := range cols {
		if seen[strings.ToLower(c.Name)] {
			return "", fmt.Errorf("%w: column %q appears twice", ErrInvalid, c.Name)
		}
		seen[strings.ToLower(c.Name)] = true
		if len(pks) > 1 {
			c.PrimaryKey = false
		}
		s, err := columnSQL(c)
		if err != nil {
			return "", err
		}
		parts = append(parts, s)
	}
	if len(pks) > 1 {
		parts = append(parts, "PRIMARY KEY ("+strings.Join(pks, ", ")+")")
	}

	return "CREATE TABLE " + quote(name) + " (\n  " + strings.Join(parts, ",\n  ") + "\n)", nil
}

func columnSQL(c ColumnDef) (string, error) {
	if err := checkIdent("column", c.Name); err != nil {
		return "", err
	}
	if err := CheckRules(c.Rules); err != nil {
		return "", err
	}
	if c.auto() != "" && c.Type != KindDatetime && c.Type != KindDate {
		return "", fmt.Errorf("%w: column %s: created() and updated() are for datetime and date columns", ErrInvalid, c.Name)
	}
	typ, err := DeclaredType(c.Type, c.Dimensions)
	if err != nil {
		return "", err
	}

	s := quote(c.Name) + " " + typ
	if c.PrimaryKey {
		s += " PRIMARY KEY"
	}
	// An INTEGER PRIMARY KEY is the rowid and can't be NULL; any other
	// primary key can unless it says NOT NULL (an SQLite quirk).
	if c.NotNull && (!c.PrimaryKey || c.Type != KindInteger) {
		s += " NOT NULL"
	}
	if c.Unique && !c.PrimaryKey {
		s += " UNIQUE"
	}
	if c.Default != nil {
		if d := strings.TrimSpace(*c.Default); strings.HasPrefix(d, "(") && !oneExpression(d) {
			return "", fmt.Errorf("%w: default %s of column %s must be one parenthesized SQL expression", ErrInvalid, d, c.Name)
		}
		s += " DEFAULT " + DefaultSQL(c.Type, *c.Default)
	} else if c.PrimaryKey && c.Type == KindUUID {
		s += " DEFAULT (uuid7_str())"
	}
	if r := c.References; r != nil {
		if err := checkIdent("table", r.Table); err != nil {
			return "", err
		}
		col := r.Column
		if col == "" {
			col = "id"
		}
		s += " REFERENCES " + quote(r.Table) + " (" + quote(col) + ")"
		switch strings.ToUpper(r.OnDelete) {
		case "CASCADE", "SET NULL", "RESTRICT", "SET DEFAULT":
			s += " ON DELETE " + strings.ToUpper(r.OnDelete)
		}
	}
	return s, nil
}

// DefaultSQL turns a friendly default into a SQL default clause value:
// now() and uuid() are functions, (expr) is raw SQL, numbers and booleans are
// literals, and anything else becomes a quoted string.
func DefaultSQL(kind Kind, v string) string {
	t := strings.TrimSpace(v)
	switch strings.ToLower(t) {
	case "now()", "current_timestamp", "created()", "updated()":
		if kind == KindDate {
			return "(date('now'))"
		}
		return "(strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))"
	case "uuid()", "gen_random_uuid()":
		return "(uuid4_str())"
	case "uuid7()":
		return "(uuid7_str())"
	case "true":
		return "1"
	case "false":
		return "0"
	case "null":
		return "NULL"
	}
	if oneExpression(t) {
		return t
	}
	if _, err := fmt.Sscanf(t, "%g", new(float64)); err == nil && isNumber(t) {
		return t
	}
	if isQuoted(t) {
		return t
	}
	return "'" + strings.ReplaceAll(t, "'", "''") + "'"
}

// oneExpression reports whether s is a single parenthesized expression, so
// a default can't close the column definition and smuggle in more SQL.
func oneExpression(s string) bool {
	if len(s) < 2 || s[0] != '(' || s[len(s)-1] != ')' {
		return false
	}
	depth := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\'' || c == '"':
			j := strings.IndexByte(s[i+1:], c)
			if j < 0 {
				return false
			}
			i += j + 1
		case c == ';' || strings.HasPrefix(s[i:], "--") || strings.HasPrefix(s[i:], "/*"):
			return false
		case c == '(':
			depth++
		case c == ')':
			depth--
			if depth == 0 && i != len(s)-1 {
				return false
			}
		}
	}
	return depth == 0
}

// isQuoted reports whether s is one single-quoted SQL string literal.
func isQuoted(s string) bool {
	return len(s) >= 2 && strings.HasPrefix(s, "'") && strings.HasSuffix(s, "'") && !strings.Contains(strings.ReplaceAll(s[1:len(s)-1], "''", ""), "'")
}

func isNumber(s string) bool {
	for i, r := range s {
		if !(r >= '0' && r <= '9' || r == '.' || (i == 0 && r == '-')) {
			return false
		}
	}
	return s != "" && s != "-" && s != "."
}

func hasColumn(cols []ColumnDef, name string) bool {
	for _, c := range cols {
		if strings.EqualFold(c.Name, name) {
			return true
		}
	}
	return false
}

func inIndex(t *Table, col string) bool {
	for _, ix := range t.Indexes {
		for _, c := range ix.Columns {
			if c == col {
				return true
			}
		}
	}
	return false
}
