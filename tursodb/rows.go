package tursodb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Actor is who makes a request: the service role (full access), anon (public
// API key) or an authenticated end user. Source says which surface it came from.
type Actor struct {
	Role   string         `json:"role"` // service, anon, authenticated
	UserID string         `json:"user_id,omitempty"`
	Claims map[string]any `json:"claims,omitempty"`
	Source string         `json:"source"` // rest, mcp, dashboard, function
}

// Write is one row write passed to hooks, twice: in the "before" phase,
// before the row is written (hooks may change New), and in the "after"
// phase, with New holding the stored row. Either may return an error to
// reject the write; the whole transaction then rolls back.
type Write struct {
	Project string
	Phase   string // before, after
	Op      string // insert, update, delete
	Table   *Table
	New     map[string]any
	Old     map[string]any
	Actor   Actor
	Tx      *sql.Tx
}

type Hook func(ctx context.Context, w *Write) error

// RejectedError is returned when a hook refuses a write. Its message is safe
// to show to API clients.
type RejectedError struct {
	Message string
	Status  int
	// Function and Event name the hook that rejected the write, when one did.
	Function string
	Event    string
}

func (e *RejectedError) Error() string { return e.Message }

func IsRejected(err error) (*RejectedError, bool) {
	var r *RejectedError
	ok := errors.As(err, &r)
	return r, ok
}

type Filter struct {
	Column string `json:"column"`
	Op     string `json:"op"` // eq neq gt gte lt lte like ilike is in, optionally prefixed with "not."
	Value  any    `json:"value"`
}

type Order struct {
	Column string `json:"column"`
	Desc   bool   `json:"desc"`
}

// Nearest orders rows by vector distance to Vector and adds a _distance column.
type Nearest struct {
	Column string    `json:"column"`
	Vector []float32 `json:"vector"`
	Metric string    `json:"metric"` // cosine (default), l2, dot
}

type Query struct {
	Columns []string `json:"columns"` // none or "*" for all; with only Embeds, none
	Embeds  []Embed  `json:"-"`
	Filters []Filter `json:"filters"`
	Order   []Order  `json:"order"`
	Limit   int      `json:"limit"`
	Offset  int      `json:"offset"`
	Count   bool     `json:"count"`
	Nearest *Nearest `json:"nearest"`

	// System lets the query read the system tables too (see SystemTables).
	// Set it for the project's admins only; clients never get them.
	System bool `json:"-"`

	// Actor is who reads; clients (anon and authenticated) don't see hidden
	// columns and only read the rows in their read scope (see ReadScope).
	// The zero value is a trusted server-side reader.
	Actor Actor `json:"-"`
}

const MaxLimit = 1000

// Select reads rows. total is -1 unless q.Count is set.
func (d *DB) Select(ctx context.Context, table string, q Query) ([]map[string]any, int64, error) {
	t, err := d.schema(ctx, table, q.System && !q.Actor.IsClient())
	if err == nil {
		err = checkSystemQuery(t, q)
	}
	if err != nil {
		return nil, 0, err
	}

	var distance, vector string
	if n := q.Nearest; n != nil {
		if distance, vector, err = nearestSQL(t, q.Actor, n); err != nil {
			return nil, 0, err
		}
		// Turso can't measure the distance to a row without a vector.
		q.Filters = append(slices.Clone(q.Filters), Filter{Column: n.Column, Op: "not.is", Value: "null"})
	}
	p, err := d.scoped(ctx, t, q)
	if err != nil {
		return nil, 0, err
	}

	cols, order, args := p.selectSQL(), p.order, p.args
	if distance != "" {
		cols += ", " + distance + " AS _distance"
		order = append([]string{"_distance ASC"}, order...)
		args = append([]any{vector}, args...)
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, MaxLimit)

	from := " FROM " + quote(table) + p.where
	stmt := "SELECT " + cols + from
	if len(order) > 0 {
		stmt += " ORDER BY " + strings.Join(order, ", ")
	}
	stmt += " LIMIT " + strconv.Itoa(limit) + " OFFSET " + strconv.Itoa(max(q.Offset, 0))

	res, err := d.reader(ctx).QueryContext(ctx, stmt, args...)
	if err != nil {
		return nil, 0, err
	}
	rows, err := scanRecords(res, t)
	if err != nil {
		return nil, 0, err
	}
	if err := d.embed(ctx, p, rows); err != nil {
		return nil, 0, err
	}
	maskSecrets(t, rows)

	total := int64(-1)
	if q.Count {
		if err := d.reader(ctx).QueryRowContext(ctx, "SELECT COUNT(*)"+from, p.args...).Scan(&total); err != nil {
			return nil, 0, err
		}
	}

	return rows, total, nil
}

// nearestSQL is the expression that measures the distance to a vector, with
// its argument.
func nearestSQL(t *Table, actor Actor, n *Nearest) (string, string, error) {
	c := t.Column(n.Column)
	if c == nil || c.Kind != KindVector || visible(t, actor, n.Column) != nil {
		var vectors []string
		for _, c := range t.Columns {
			if c.Kind == KindVector && visible(t, actor, c.Name) == nil {
				vectors = append(vectors, c.Name)
			}
		}
		return "", "", fmt.Errorf("%w: %q is not a vector column on %s%s", ErrInvalid, n.Column, t.Name, suggest(n.Column, vectors, "vector columns"))
	}
	fn := map[string]string{"": "vector_distance_cos", "cosine": "vector_distance_cos", "l2": "vector_distance_l2", "dot": "vector_distance_dot"}[strings.ToLower(n.Metric)]
	if fn == "" {
		return "", "", fmt.Errorf("%w: metric must be cosine, l2 or dot", ErrInvalid)
	}
	_, vec, err := encode(*c, n.Vector)
	if err != nil {
		return "", "", err
	}
	return fn + "(" + quote(c.Name) + ", vector32(?))", vec.(string), nil
}

// Insert adds rows one by one in a transaction, running hooks for each, and
// returns the stored rows.
func (d *DB) Insert(ctx context.Context, table string, records []map[string]any, actor Actor) ([]map[string]any, error) {
	t, err := d.writableTable(ctx, table)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return []map[string]any{}, nil
	}
	if err := systemRows(t, actor, "insert"); err != nil {
		return nil, err
	}
	if actor.IsClient() && actor.UserID == "" {
		if err := signIn(t); err != nil {
			return nil, err
		}
	}

	ctx, scope, err := d.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer scope.rollback()
	tx := scope.tx

	hooks := d.manager.writeHooks()
	var out []map[string]any
	for i, rec := range records {
		if err := writable(t, actor, rec); err != nil {
			return nil, err
		}
		if rec, err = owned(t, actor, rec); err != nil {
			return nil, err
		}
		w := &Write{Project: d.Ref, Phase: "before", Op: "insert", Table: t, New: rec, Actor: actor, Tx: tx}
		if err := runHooks(ctx, hooks, w); err != nil {
			return nil, err
		}

		if err := unknownColumns(t, w.New); err != nil {
			return nil, err
		}
		invalid, err := validate(ctx, tx, t, w.New, nil, -1)
		if err != nil {
			return nil, err
		}
		if invalid != nil {
			if len(records) > 1 {
				invalid.Row = i
			}
			return nil, invalid
		}

		var names, marks []string
		var args []any
		now := time.Now().UTC()
		for _, c := range t.Columns {
			v, ok := w.New[c.Name]
			if !ok && c.Auto != "" {
				v, ok = stamp(c.Kind, now), true
			}
			if !ok {
				continue
			}
			mark, arg, err := encode(c, v)
			if err != nil {
				return nil, err
			}
			names = append(names, quote(c.Name))
			marks = append(marks, mark)
			args = append(args, arg)
		}

		stmt := "INSERT INTO " + quote(table) + " DEFAULT VALUES RETURNING *"
		if len(names) > 0 {
			stmt = "INSERT INTO " + quote(table) + " (" + strings.Join(names, ", ") + ") VALUES (" + strings.Join(marks, ", ") + ") RETURNING *"
		}
		rows, err := tx.QueryContext(ctx, stmt, args...)
		if err != nil {
			return nil, err
		}
		got, err := scanRecords(rows, t)
		if err != nil {
			return nil, err
		}
		for _, row := range got {
			scope.record(Change{Project: d.Ref, Table: table, Type: "INSERT", Record: row, Count: 1, Source: actor.Source, Hidden: t.HiddenColumns()})
			if err := runHooks(ctx, hooks, &Write{Project: d.Ref, Phase: "after", Op: "insert", Table: t, New: row, Actor: actor, Tx: tx}); err != nil {
				return nil, err
			}
		}
		out = append(out, got...)
	}

	if err := scope.commit(); err != nil {
		return nil, err
	}
	return shown(t, actor, out), nil
}

// Update changes every row matching filters (at least one is required) and
// returns the updated rows.
func (d *DB) Update(ctx context.Context, table string, filters []Filter, values map[string]any, actor Actor) ([]map[string]any, error) {
	t, err := d.writableTable(ctx, table)
	if err != nil {
		return nil, err
	}
	if len(filters) == 0 {
		return nil, fmt.Errorf("%w: update needs at least one filter", ErrInvalid)
	}
	if err := unknownColumns(t, values); err != nil {
		return nil, err
	}
	if err := writable(t, actor, values); err != nil {
		return nil, err
	}
	visible, err := d.writeScope(ctx, t, actor)
	if err != nil {
		return nil, err
	}

	ctx, scope, err := d.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer scope.rollback()
	tx := scope.tx

	olds, rowids, err := d.matching(ctx, tx, t, actor, filters, visible)
	if err != nil {
		return nil, err
	}

	hooks := d.manager.writeHooks()
	var news []map[string]any
	for i, old := range olds {
		changed := make(map[string]any, len(values))
		for k, v := range values {
			changed[k] = v
		}
		w := &Write{Project: d.Ref, Phase: "before", Op: "update", Table: t, New: changed, Old: old, Actor: actor, Tx: tx}
		if err := runHooks(ctx, hooks, w); err != nil {
			return nil, err
		}
		if err := unknownColumns(t, w.New); err != nil {
			return nil, err
		}
		if err := systemWrite(t, actor, w.New); err != nil {
			return nil, err
		}
		invalid, err := validate(ctx, tx, t, w.New, old, rowids[i])
		if err != nil {
			return nil, err
		}
		if invalid != nil {
			return nil, invalid
		}

		sets := touched(t, w.New, values, actor)
		var args []any
		for _, c := range t.Columns {
			v, ok := w.New[c.Name]
			if !ok {
				continue
			}
			mark, arg, err := encode(c, v)
			if err != nil {
				return nil, err
			}
			sets = append(sets, quote(c.Name)+" = "+mark)
			args = append(args, arg)
		}
		if len(sets) == 0 {
			news = append(news, old)
			continue
		}
		args = append(args, rowids[i])
		rows, err := tx.QueryContext(ctx, "UPDATE "+quote(table)+" SET "+strings.Join(sets, ", ")+" WHERE rowid = ? RETURNING *", args...)
		if err != nil {
			return nil, err
		}
		got, err := scanRecords(rows, t)
		if err != nil {
			return nil, err
		}
		for _, row := range got {
			scope.record(Change{Project: d.Ref, Table: table, Type: "UPDATE", Record: row, OldRecord: old, Count: 1, Source: actor.Source, Hidden: t.HiddenColumns()})
			if err := runHooks(ctx, hooks, &Write{Project: d.Ref, Phase: "after", Op: "update", Table: t, New: row, Old: old, Actor: actor, Tx: tx}); err != nil {
				return nil, err
			}
		}
		news = append(news, got...)
	}

	if err := scope.commit(); err != nil {
		return nil, err
	}
	if news == nil {
		news = []map[string]any{}
	}
	return shown(t, actor, news), nil
}

// Delete removes every row matching filters (at least one is required) and
// returns the deleted rows.
func (d *DB) Delete(ctx context.Context, table string, filters []Filter, actor Actor) ([]map[string]any, error) {
	t, err := d.writableTable(ctx, table)
	if err != nil {
		return nil, err
	}
	if len(filters) == 0 {
		return nil, fmt.Errorf("%w: delete needs at least one filter", ErrInvalid)
	}
	if err := systemRows(t, actor, "delete"); err != nil {
		return nil, err
	}
	visible, err := d.writeScope(ctx, t, actor)
	if err != nil {
		return nil, err
	}

	ctx, scope, err := d.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer scope.rollback()
	tx := scope.tx

	olds, rowids, err := d.matching(ctx, tx, t, actor, filters, visible)
	if err != nil {
		return nil, err
	}

	hooks := d.manager.writeHooks()
	for i, old := range olds {
		w := &Write{Project: d.Ref, Phase: "before", Op: "delete", Table: t, Old: old, Actor: actor, Tx: tx}
		if err := runHooks(ctx, hooks, w); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+quote(table)+" WHERE rowid = ?", rowids[i]); err != nil {
			return nil, err
		}
		scope.record(Change{Project: d.Ref, Table: table, Type: "DELETE", OldRecord: old, Count: 1, Source: actor.Source, Hidden: t.HiddenColumns()})
		if err := runHooks(ctx, hooks, &Write{Project: d.Ref, Phase: "after", Op: "delete", Table: t, Old: old, Actor: actor, Tx: tx}); err != nil {
			return nil, err
		}
	}

	if err := scope.commit(); err != nil {
		return nil, err
	}
	if olds == nil {
		olds = []map[string]any{}
	}
	return shown(t, actor, olds), nil
}

func (d *DB) writableTable(ctx context.Context, table string) (*Table, error) {
	t, err := d.Schema(ctx, table)
	if err != nil {
		return nil, err
	}
	if t.Type != "table" {
		return nil, fmt.Errorf("%w: %s is a view and cannot be written to", ErrInvalid, table)
	}
	return t, nil
}

// writeScope is the read scope of a client's update or delete: it can only
// change rows it can see. The anon key can't change rows of a table with
// an owner column at all.
func (d *DB) writeScope(ctx context.Context, t *Table, actor Actor) (Scope, error) {
	if actor.IsClient() && actor.UserID == "" {
		if err := signIn(t); err != nil {
			return nil, err
		}
	}
	return d.ReadScope(ctx, t, actor)
}

func (d *DB) matching(ctx context.Context, tx *sql.Tx, t *Table, actor Actor, filters []Filter, scope Scope) ([]map[string]any, []int64, error) {
	where, args, err := whereSQL(t, actor, filters, scope)
	if err != nil {
		return nil, nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT rowid AS _tp_rowid, * FROM "+quote(t.Name)+where, args...)
	if err != nil {
		return nil, nil, err
	}
	recs, err := scanRecords(rows, t)
	if err != nil {
		return nil, nil, err
	}
	ids := make([]int64, len(recs))
	for i, r := range recs {
		ids[i], _ = r["_tp_rowid"].(int64)
		delete(r, "_tp_rowid")
	}
	return recs, ids, nil
}

func runHooks(ctx context.Context, hooks []Hook, w *Write) error {
	if w.New == nil && w.Op != "delete" {
		w.New = map[string]any{}
	}
	for _, h := range hooks {
		if err := h(ctx, w); err != nil {
			return err
		}
	}
	return nil
}

func unknownColumns(t *Table, rec map[string]any) error {
	for k := range rec {
		if t.Column(k) == nil {
			return fmt.Errorf("%w: column %q does not exist on %s%s", ErrInvalid, k, t.Name, suggest(k, t.columnNames(Actor{Role: "anon"}), "columns"))
		}
	}
	return nil
}

// whereSQL turns the reader's filters and read scope into a WHERE clause.
// The scope's filters may use hidden columns: they come from the table's
// owner column and hooks, not from the reader.
func whereSQL(t *Table, actor Actor, filters []Filter, scope Scope) (string, []any, error) {
	var parts []string
	var args []any
	for _, f := range filters {
		if t.Column(f.Column) == nil || visible(t, actor, f.Column) != nil {
			if related, _, dotted := strings.Cut(f.Column, "."); dotted {
				return "", nil, fmt.Errorf("%w: to filter on %s, add %s(...) to the selected columns", ErrInvalid, f.Column, related)
			}
			return "", nil, fmt.Errorf("%w: cannot filter on unknown column %q%s", ErrInvalid, f.Column, suggest(f.Column, t.columnNames(actor), "columns"))
		}
		expr, a, err := filterSQL(t.Column(f.Column), f)
		if err != nil {
			return "", nil, err
		}
		parts = append(parts, expr)
		args = append(args, a...)
	}
	for _, group := range scope {
		if len(group) == 0 {
			group = []Filter{{Column: t.Columns[0].Name, Op: "in", Value: []any{}}}
		}
		alternatives := make([]string, 0, len(group))
		for _, f := range group {
			c := t.Column(f.Column)
			if c == nil {
				return "", nil, fmt.Errorf("%w: read scope: column %q does not exist on %s", ErrInvalid, f.Column, t.Name)
			}
			expr, a, err := filterSQL(c, f)
			if err != nil {
				return "", nil, err
			}
			alternatives = append(alternatives, expr)
			args = append(args, a...)
		}
		parts = append(parts, "("+strings.Join(alternatives, " OR ")+")")
	}

	if len(parts) == 0 {
		return "", nil, nil
	}
	return " WHERE " + strings.Join(parts, " AND "), args, nil
}

func filterSQL(c *Column, f Filter) (string, []any, error) {
	var args []any
	op, negate := strings.CutPrefix(strings.ToLower(f.Op), "not.")
	col := quote(c.Name)

	var expr string
	switch op {
	case "eq", "neq", "gt", "gte", "lt", "lte":
		sym := map[string]string{"eq": "=", "neq": "!=", "gt": ">", "gte": ">=", "lt": "<", "lte": "<="}[op]
		mark, arg, err := encode(*c, asNumber(c.Kind, f.Value))
		if err != nil {
			return "", nil, err
		}
		expr = col + " " + sym + " " + mark
		args = append(args, arg)
	case "like", "ilike":
		pattern := strings.ReplaceAll(fmt.Sprint(f.Value), "*", "%")
		expr = col + " LIKE ?"
		if op == "like" {
			// LIKE ignores case, so match with GLOB, keeping LIKE's wildcards.
			expr = col + " GLOB ?"
			pattern = strings.NewReplacer("%", "*", "_", "?", "?", "[?]", "[", "[[]").Replace(pattern)
		}
		args = append(args, pattern)
	case "is":
		switch strings.ToLower(fmt.Sprint(f.Value)) {
		case "null", "<nil>":
			expr = col + " IS NULL"
		case "true":
			expr = col + " = 1"
		case "false":
			expr = col + " = 0"
		default:
			return "", nil, fmt.Errorf("%w: is accepts null, true or false", ErrInvalid)
		}
	case "in":
		vals, err := listValue(f.Value)
		if err != nil {
			return "", nil, err
		}
		if len(vals) == 0 {
			// Never true. Turso drops the parameters next to a literal 0, and
			// then refuses their arguments.
			expr = col + " IS NOT " + col
			break
		}
		marks := make([]string, len(vals))
		for i, v := range vals {
			mark, arg, err := encode(*c, asNumber(c.Kind, v))
			if err != nil {
				return "", nil, err
			}
			marks[i] = mark
			args = append(args, arg)
		}
		expr = col + " IN (" + strings.Join(marks, ", ") + ")"
	default:
		return "", nil, fmt.Errorf("%w: unknown filter operator %q (use eq, neq, gt, gte, lt, lte, like, ilike, is or in, optionally prefixed with not.)", ErrInvalid, f.Op)
	}

	if negate {
		expr = "NOT (" + expr + ")"
	}
	return expr, args, nil
}

// asNumber turns a filter value sent as text into a number for numeric
// columns, so it compares as one.
func asNumber(kind Kind, v any) any {
	s, ok := v.(string)
	if !ok {
		return v
	}
	switch kind {
	case KindInteger:
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n
		}
		fallthrough
	case KindReal, KindNumeric:
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return f
		}
	}
	return v
}

func listValue(v any) ([]any, error) {
	switch x := v.(type) {
	case []any:
		return x, nil
	case []string:
		out := make([]any, len(x))
		for i, s := range x {
			out[i] = s
		}
		return out, nil
	case string:
		s := strings.TrimSuffix(strings.TrimPrefix(x, "("), ")")
		if s == "" {
			return nil, nil
		}
		var out []any
		for _, p := range strings.Split(s, ",") {
			out = append(out, strings.Trim(strings.TrimSpace(p), `"`))
		}
		return out, nil
	}
	return nil, fmt.Errorf("%w: in expects a list", ErrInvalid)
}

func scanRecords(rows *sql.Rows, t *Table) ([]map[string]any, error) {
	out := []map[string]any{}
	err := eachRecord(rows, t, func(rec map[string]any, _ int) error {
		out = append(out, rec)
		return nil
	})
	return out, err
}

// eachRecord calls visit with each row and the size of its text and blobs.
func eachRecord(rows *sql.Rows, t *Table, visit func(rec map[string]any, size int) error) error {
	defer rows.Close()

	names, err := rows.Columns()
	if err != nil {
		return err
	}
	for rows.Next() {
		vals := make([]any, len(names))
		ptrs := make([]any, len(names))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		rec := make(map[string]any, len(names))
		size := 0
		for i, n := range names {
			var col *Column
			if t != nil {
				col = t.Column(n)
			}
			rec[n] = decode(col, vals[i])
			switch v := vals[i].(type) {
			case string:
				size += len(v)
			case []byte:
				size += len(v)
			}
		}
		if err := visit(rec, size); err != nil {
			return err
		}
	}
	return rows.Err()
}
