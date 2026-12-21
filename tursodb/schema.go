package tursodb

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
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
}

type Reference struct {
	Table    string `json:"table"`
	Column   string `json:"column"`
	OnDelete string `json:"on_delete,omitempty"`
}

type Index struct {
	Name    string   `json:"name"`
	Unique  bool     `json:"unique"`
	Columns []string `json:"columns"`
	Origin  string   `json:"origin"` // c = CREATE INDEX, u = UNIQUE constraint, pk = primary key
}

type Table struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"` // table or view
	Columns  []Column `json:"columns"`
	Indexes  []Index  `json:"indexes"`
	RowCount int64    `json:"row_count"`
	SQL      string   `json:"sql"`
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
	}

	return tables, nil
}

// Table describes one table or view, or returns ErrNotFound.
func (d *DB) Table(ctx context.Context, name string) (*Table, error) {
	t := Table{Name: name}
	err := d.SQL.QueryRowContext(ctx, "SELECT name, type, COALESCE(sql, '') FROM sqlite_schema WHERE type IN ('table', 'view') AND name = ?", name).Scan(&t.Name, &t.Type, &t.SQL)
	if err == sql.ErrNoRows || (err == nil && IsInternal(t.Name)) {
		return nil, fmt.Errorf("%w: table %q does not exist", ErrNotFound, name)
	}
	if err != nil {
		return nil, err
	}
	if err := d.describe(ctx, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

func (d *DB) describe(ctx context.Context, t *Table) error {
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
		if dflt.Valid {
			v := dflt.String
			c.Default = &v
		}
		t.Columns = append(t.Columns, c)
	}
	cols.Close()

	if t.Type == "view" {
		return d.SQL.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+quote(t.Name)).Scan(&t.RowCount)
	}

	fks, err := d.SQL.QueryContext(ctx, `SELECT "table", "from", COALESCE("to", ''), on_delete FROM pragma_foreign_key_list(?)`, t.Name)
	if err != nil {
		return err
	}
	for fks.Next() {
		var ref Reference
		var from string
		if err := fks.Scan(&ref.Table, &from, &ref.Column, &ref.OnDelete); err != nil {
			fks.Close()
			return err
		}
		if c := t.Column(from); c != nil {
			r := ref
			c.References = &r
		}
	}
	fks.Close()

	idx, err := d.SQL.QueryContext(ctx, `SELECT name, "unique", origin FROM pragma_index_list(?)`, t.Name)
	if err != nil {
		return err
	}
	for idx.Next() {
		var ix Index
		var unique int64
		if err := idx.Scan(&ix.Name, &unique, &ix.Origin); err != nil {
			idx.Close()
			return err
		}
		ix.Unique = unique != 0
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
}

// TableDef describes a table to create. Without a primary key column, an
// integer `id` primary key is added. Timestamps adds created_at.
type TableDef struct {
	Name       string      `json:"name"`
	Columns    []ColumnDef `json:"columns"`
	Timestamps bool        `json:"timestamps"`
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
	if !hasPK {
		cols = append([]ColumnDef{{Name: "id", Type: KindInteger, PrimaryKey: true}}, cols...)
	}
	if def.Timestamps && !hasColumn(cols, "created_at") {
		now := "now()"
		cols = append(cols, ColumnDef{Name: "created_at", Type: KindDatetime, NotNull: true, Default: &now})
	}

	ddl, err := createSQL(def.Name, cols)
	if err != nil {
		return nil, err
	}
	if _, err := d.SQL.ExecContext(ctx, ddl); err != nil {
		return nil, err
	}

	d.schemaChanged(def.Name)
	return d.Table(ctx, def.Name)
}

func (d *DB) DropTable(ctx context.Context, name string) error {
	t, err := d.Table(ctx, name)
	if err != nil {
		return err
	}
	kind := "TABLE"
	if t.Type == "view" {
		kind = "VIEW"
	}
	if _, err := d.SQL.ExecContext(ctx, "DROP "+kind+" "+quote(name)); err != nil {
		return err
	}
	d.schemaChanged(name)
	return nil
}

func (d *DB) RenameTable(ctx context.Context, from, to string) error {
	if err := checkIdent("table", to); err != nil {
		return err
	}
	if _, err := d.Table(ctx, from); err != nil {
		return err
	}
	if _, err := d.SQL.ExecContext(ctx, "ALTER TABLE "+quote(from)+" RENAME TO "+quote(to)); err != nil {
		return err
	}
	d.schemaChanged(to)
	return nil
}

func (d *DB) AddColumn(ctx context.Context, table string, col ColumnDef) (*Table, error) {
	if _, err := d.Table(ctx, table); err != nil {
		return nil, err
	}
	if col.PrimaryKey || col.Unique {
		return d.rebuild(ctx, table, func(defs []ColumnDef) ([]ColumnDef, map[string]string, error) {
			return append(defs, col), nil, nil
		})
	}
	sqlDef, err := columnSQL(col)
	if err != nil {
		return nil, err
	}
	if _, err := d.SQL.ExecContext(ctx, "ALTER TABLE "+quote(table)+" ADD COLUMN "+sqlDef); err != nil {
		return nil, err
	}
	d.schemaChanged(table)
	return d.Table(ctx, table)
}

func (d *DB) RenameColumn(ctx context.Context, table, from, to string) (*Table, error) {
	if err := checkIdent("column", to); err != nil {
		return nil, err
	}
	t, err := d.Table(ctx, table)
	if err != nil {
		return nil, err
	}
	if t.Column(from) == nil {
		return nil, fmt.Errorf("%w: column %q does not exist on %s", ErrNotFound, from, table)
	}
	if _, err := d.SQL.ExecContext(ctx, "ALTER TABLE "+quote(table)+" RENAME COLUMN "+quote(from)+" TO "+quote(to)); err != nil {
		return nil, err
	}
	d.schemaChanged(table)
	return d.Table(ctx, table)
}

func (d *DB) DropColumn(ctx context.Context, table, name string) (*Table, error) {
	t, err := d.Table(ctx, table)
	if err != nil {
		return nil, err
	}
	c := t.Column(name)
	if c == nil {
		return nil, fmt.Errorf("%w: column %q does not exist on %s", ErrNotFound, name, table)
	}
	if c.PrimaryKey || c.Unique || inIndex(t, name) {
		return d.rebuild(ctx, table, func(defs []ColumnDef) ([]ColumnDef, map[string]string, error) {
			var out []ColumnDef
			for _, def := range defs {
				if def.Name != name {
					out = append(out, def)
				}
			}
			return out, nil, nil
		})
	}
	if _, err := d.SQL.ExecContext(ctx, "ALTER TABLE "+quote(table)+" DROP COLUMN "+quote(name)); err != nil {
		return nil, err
	}
	d.schemaChanged(table)
	return d.Table(ctx, table)
}

// AlterColumn changes a column's name, type, nullability, default, uniqueness
// or reference by rebuilding the table and copying its rows.
func (d *DB) AlterColumn(ctx context.Context, table, name string, col ColumnDef) (*Table, error) {
	return d.rebuild(ctx, table, func(defs []ColumnDef) ([]ColumnDef, map[string]string, error) {
		found := false
		for i := range defs {
			if defs[i].Name == name {
				defs[i] = col
				found = true
			}
		}
		if !found {
			return nil, nil, fmt.Errorf("%w: column %q does not exist on %s", ErrNotFound, name, table)
		}
		return defs, map[string]string{col.Name: name}, nil
	})
}

func (d *DB) CreateIndex(ctx context.Context, table, name string, columns []string, unique bool) (*Table, error) {
	t, err := d.Table(ctx, table)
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

func (d *DB) DropIndex(ctx context.Context, name string) error {
	if _, err := d.SQL.ExecContext(ctx, "DROP INDEX "+quote(name)); err != nil {
		return err
	}
	d.schemaChanged("")
	return nil
}

func (d *DB) schemaChanged(table string) {
	d.manager.Bus.Publish(Change{Project: d.Ref, Table: table, Type: "SCHEMA", Source: "ddl"})
}

// rebuild recreates a table from changed column definitions. rename maps new
// column names to the old names whose data they take.
func (d *DB) rebuild(ctx context.Context, table string, change func([]ColumnDef) ([]ColumnDef, map[string]string, error)) (*Table, error) {
	t, err := d.Table(ctx, table)
	if err != nil {
		return nil, err
	}
	if t.Type != "table" {
		return nil, fmt.Errorf("%w: %s is a view", ErrInvalid, table)
	}

	defs := make([]ColumnDef, len(t.Columns))
	for i, c := range t.Columns {
		defs[i] = defOf(c)
	}
	newDefs, rename, err := change(defs)
	if err != nil {
		return nil, err
	}

	tmp := "_tp_rebuild_" + table
	ddl, err := createSQL(tmp, newDefs)
	if err != nil {
		return nil, err
	}

	var into, from []string
	for _, nd := range newDefs {
		src := nd.Name
		if old, ok := rename[nd.Name]; ok {
			src = old
		}
		if t.Column(src) != nil {
			into = append(into, quote(nd.Name))
			from = append(from, quote(src))
		}
	}

	var indexes []string
	rows, err := d.SQL.QueryContext(ctx, "SELECT sql FROM sqlite_schema WHERE type = 'index' AND tbl_name = ? AND sql IS NOT NULL", table)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var s string
		rows.Scan(&s)
		indexes = append(indexes, s)
	}
	rows.Close()

	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	steps := []string{ddl}
	if len(into) > 0 {
		steps = append(steps, "INSERT INTO "+quote(tmp)+" ("+strings.Join(into, ", ")+") SELECT "+strings.Join(from, ", ")+" FROM "+quote(table))
	}
	steps = append(steps, "DROP TABLE "+quote(table), "ALTER TABLE "+quote(tmp)+" RENAME TO "+quote(table))
	for _, s := range steps {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			return nil, fmt.Errorf("rebuild %s: %w", table, err)
		}
	}
	for _, s := range indexes {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			// An index on a dropped column can't come back...
			continue
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	d.schemaChanged(table)
	return d.Table(ctx, table)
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

func defOf(c Column) ColumnDef {
	def := ColumnDef{Name: c.Name, Type: c.Kind, Dimensions: c.Dimensions, NotNull: c.NotNull, PrimaryKey: c.PrimaryKey, Unique: c.Unique, References: c.References}
	if c.Default != nil {
		raw := "(" + *c.Default + ")"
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
	typ, err := DeclaredType(c.Type, c.Dimensions)
	if err != nil {
		return "", err
	}

	s := quote(c.Name) + " " + typ
	if c.PrimaryKey {
		s += " PRIMARY KEY"
	}
	if c.NotNull && !c.PrimaryKey {
		s += " NOT NULL"
	}
	if c.Unique && !c.PrimaryKey {
		s += " UNIQUE"
	}
	if c.Default != nil {
		s += " DEFAULT " + DefaultSQL(c.Type, *c.Default)
	} else if c.PrimaryKey && c.Type == KindUUID {
		s += " DEFAULT (uuid4_str())"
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
	case "now()", "current_timestamp":
		if kind == KindDate {
			return "(date('now'))"
		}
		return "(strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))"
	case "uuid()", "gen_random_uuid()":
		return "(uuid4_str())"
	case "true":
		return "1"
	case "false":
		return "0"
	case "null":
		return "NULL"
	}
	if strings.HasPrefix(t, "(") && strings.HasSuffix(t, ")") {
		return t
	}
	if _, err := fmt.Sscanf(t, "%g", new(float64)); err == nil && isNumber(t) {
		return t
	}
	if strings.HasPrefix(t, "'") && strings.HasSuffix(t, "'") && len(t) >= 2 {
		return t
	}
	return "'" + strings.ReplaceAll(t, "'", "''") + "'"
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
