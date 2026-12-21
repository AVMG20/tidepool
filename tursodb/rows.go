package tursodb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Actor is who makes a request: the service role (full access), anon (public
// API key) or an authenticated end user. Source says which surface it came from.
type Actor struct {
	Role   string         `json:"role"` // service, anon, authenticated
	UserID string         `json:"user_id,omitempty"`
	Claims map[string]any `json:"claims,omitempty"`
	Source string         `json:"source"` // rest, mcp, dashboard, function
}

// Write is one row write passed to hooks. Hooks may change New before an
// insert or update, and return an error to reject the write.
type Write struct {
	Project string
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
	Columns []string `json:"columns"`
	Filters []Filter `json:"filters"`
	Order   []Order  `json:"order"`
	Limit   int      `json:"limit"`
	Offset  int      `json:"offset"`
	Count   bool     `json:"count"`
	Nearest *Nearest `json:"nearest"`
}

const MaxLimit = 1000

// Select reads rows. total is -1 unless q.Count is set.
func (d *DB) Select(ctx context.Context, table string, q Query) ([]map[string]any, int64, error) {
	t, err := d.Table(ctx, table)
	if err != nil {
		return nil, 0, err
	}

	cols := "*"
	if len(q.Columns) > 0 && !(len(q.Columns) == 1 && q.Columns[0] == "*") {
		quoted := make([]string, len(q.Columns))
		for i, c := range q.Columns {
			if t.Column(c) == nil {
				return nil, 0, fmt.Errorf("%w: column %q does not exist on %s", ErrInvalid, c, table)
			}
			quoted[i] = quote(c)
		}
		cols = strings.Join(quoted, ", ")
	}

	where, args, err := whereSQL(t, q.Filters)
	if err != nil {
		return nil, 0, err
	}

	var orderSQL []string
	if n := q.Nearest; n != nil {
		c := t.Column(n.Column)
		if c == nil || c.Kind != KindVector {
			return nil, 0, fmt.Errorf("%w: %q is not a vector column on %s", ErrInvalid, n.Column, table)
		}
		fn := map[string]string{"": "vector_distance_cos", "cosine": "vector_distance_cos", "l2": "vector_distance_l2", "dot": "vector_distance_dot"}[strings.ToLower(n.Metric)]
		if fn == "" {
			return nil, 0, fmt.Errorf("%w: metric must be cosine, l2 or dot", ErrInvalid)
		}
		_, vec, err := encode(*c, n.Vector)
		if err != nil {
			return nil, 0, err
		}
		cols += ", " + fn + "(" + quote(c.Name) + ", vector32(?)) AS _distance"
		args = append([]any{vec}, args...)
		orderSQL = append(orderSQL, "_distance ASC")
	}
	for _, o := range q.Order {
		if t.Column(o.Column) == nil {
			return nil, 0, fmt.Errorf("%w: cannot order by unknown column %q", ErrInvalid, o.Column)
		}
		dir := "ASC"
		if o.Desc {
			dir = "DESC"
		}
		orderSQL = append(orderSQL, quote(o.Column)+" "+dir)
	}

	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, MaxLimit)

	stmt := "SELECT " + cols + " FROM " + quote(table) + where
	if len(orderSQL) > 0 {
		stmt += " ORDER BY " + strings.Join(orderSQL, ", ")
	}
	stmt += " LIMIT " + strconv.Itoa(limit) + " OFFSET " + strconv.Itoa(max(q.Offset, 0))

	rows, err := d.SQL.QueryContext(ctx, stmt, args...)
	if err != nil {
		return nil, 0, err
	}
	out, err := scanRecords(rows, t)
	if err != nil {
		return nil, 0, err
	}

	total := int64(-1)
	if q.Count {
		countArgs := args
		if q.Nearest != nil {
			countArgs = args[1:]
		}
		if err := d.SQL.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+quote(table)+where, countArgs...).Scan(&total); err != nil {
			return nil, 0, err
		}
	}

	return out, total, nil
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

	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	hooks := d.manager.writeHooks()
	var out []map[string]any
	for _, rec := range records {
		w := &Write{Project: d.Ref, Op: "insert", Table: t, New: rec, Actor: actor, Tx: tx}
		if err := runHooks(ctx, hooks, w); err != nil {
			return nil, err
		}

		var names, marks []string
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
			names = append(names, quote(c.Name))
			marks = append(marks, mark)
			args = append(args, arg)
		}
		if err := unknownColumns(t, w.New); err != nil {
			return nil, err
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
		out = append(out, got...)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	for _, rec := range out {
		d.manager.Bus.Publish(Change{Project: d.Ref, Table: table, Type: "INSERT", Record: rec, Count: 1, Source: actor.Source})
	}
	return out, nil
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

	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	olds, rowids, err := d.matching(ctx, tx, t, filters)
	if err != nil {
		return nil, err
	}

	hooks := d.manager.writeHooks()
	var news, oldOut []map[string]any
	for i, old := range olds {
		changed := make(map[string]any, len(values))
		for k, v := range values {
			changed[k] = v
		}
		w := &Write{Project: d.Ref, Op: "update", Table: t, New: changed, Old: old, Actor: actor, Tx: tx}
		if err := runHooks(ctx, hooks, w); err != nil {
			return nil, err
		}
		if err := unknownColumns(t, w.New); err != nil {
			return nil, err
		}

		var sets []string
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
			oldOut = append(oldOut, old)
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
		news = append(news, got...)
		oldOut = append(oldOut, old)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	for i, rec := range news {
		d.manager.Bus.Publish(Change{Project: d.Ref, Table: table, Type: "UPDATE", Record: rec, OldRecord: oldOut[i], Count: 1, Source: actor.Source})
	}
	if news == nil {
		news = []map[string]any{}
	}
	return news, nil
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

	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	olds, rowids, err := d.matching(ctx, tx, t, filters)
	if err != nil {
		return nil, err
	}

	hooks := d.manager.writeHooks()
	for i, old := range olds {
		w := &Write{Project: d.Ref, Op: "delete", Table: t, Old: old, Actor: actor, Tx: tx}
		if err := runHooks(ctx, hooks, w); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+quote(table)+" WHERE rowid = ?", rowids[i]); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	for _, old := range olds {
		d.manager.Bus.Publish(Change{Project: d.Ref, Table: table, Type: "DELETE", OldRecord: old, Count: 1, Source: actor.Source})
	}
	if olds == nil {
		olds = []map[string]any{}
	}
	return olds, nil
}

func (d *DB) writableTable(ctx context.Context, table string) (*Table, error) {
	t, err := d.Table(ctx, table)
	if err != nil {
		return nil, err
	}
	if t.Type != "table" {
		return nil, fmt.Errorf("%w: %s is a view and cannot be written to", ErrInvalid, table)
	}
	return t, nil
}

func (d *DB) matching(ctx context.Context, tx *sql.Tx, t *Table, filters []Filter) ([]map[string]any, []int64, error) {
	where, args, err := whereSQL(t, filters)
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
			return fmt.Errorf("%w: column %q does not exist on %s", ErrInvalid, k, t.Name)
		}
	}
	return nil
}

func whereSQL(t *Table, filters []Filter) (string, []any, error) {
	if len(filters) == 0 {
		return "", nil, nil
	}

	var parts []string
	var args []any
	for _, f := range filters {
		c := t.Column(f.Column)
		if c == nil {
			return "", nil, fmt.Errorf("%w: cannot filter on unknown column %q", ErrInvalid, f.Column)
		}
		op, negate := strings.CutPrefix(strings.ToLower(f.Op), "not.")
		col := quote(c.Name)

		var expr string
		switch op {
		case "eq", "neq", "gt", "gte", "lt", "lte":
			sym := map[string]string{"eq": "=", "neq": "!=", "gt": ">", "gte": ">=", "lt": "<", "lte": "<="}[op]
			mark, arg, err := encode(*c, f.Value)
			if err != nil {
				return "", nil, err
			}
			expr = col + " " + sym + " " + mark
			args = append(args, arg)
		case "like", "ilike":
			pattern := strings.ReplaceAll(fmt.Sprint(f.Value), "*", "%")
			if op == "like" {
				expr = col + " GLOB ?"
				pattern = strings.ReplaceAll(pattern, "%", "*")
			} else {
				expr = col + " LIKE ?"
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
				expr = "0"
				break
			}
			marks := make([]string, len(vals))
			for i, v := range vals {
				mark, arg, err := encode(*c, v)
				if err != nil {
					return "", nil, err
				}
				marks[i] = mark
				args = append(args, arg)
			}
			expr = col + " IN (" + strings.Join(marks, ", ") + ")"
		default:
			return "", nil, fmt.Errorf("%w: unknown filter operator %q", ErrInvalid, f.Op)
		}

		if negate {
			expr = "NOT (" + expr + ")"
		}
		parts = append(parts, expr)
	}

	return " WHERE " + strings.Join(parts, " AND "), args, nil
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
	defer rows.Close()

	names, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for rows.Next() {
		vals := make([]any, len(names))
		ptrs := make([]any, len(names))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		rec := make(map[string]any, len(names))
		for i, n := range names {
			var col *Column
			if t != nil {
				col = t.Column(n)
			}
			rec[n] = decode(col, vals[i])
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}
