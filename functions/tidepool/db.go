package tidepool

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"app/tursodb"
)

// DB is the project database. Query, First and Exec run raw SQL; Select,
// Insert, Update and Delete go through the data plane, so they convert
// column types and run the table's hooks. Inside before and after hooks all
// of them run in the write's transaction and commit or roll back with it.
type DB struct {
	ctx   context.Context
	db    *tursodb.DB
	tx    *sql.Tx
	actor tursodb.Actor
	quota func() error
}

// Where matches rows whose columns equal the given values.
type Where map[string]any

// Query selects rows. Order is "column" or "column.desc", comma-separated.
type Query struct {
	Where   Where    `json:"where"`
	Columns []string `json:"columns"`
	Order   string   `json:"order"`
	Limit   int      `json:"limit"`
	Offset  int      `json:"offset"`
}

// NewDB is used by the runtime. A non-nil tx binds raw SQL to a hook's
// write. quota, when set, refuses writes once the owner's storage is used up.
func NewDB(ctx context.Context, db *tursodb.DB, tx *sql.Tx, actor tursodb.Actor, quota func() error) *DB {
	return &DB{ctx: ctx, db: db, tx: tx, actor: actor, quota: quota}
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func (d *DB) conn() querier {
	if d.tx != nil {
		return d.tx
	}
	return d.db.SQL
}

// Query runs SQL and returns every row as a map of column to value.
// Integers are int64, reals float64, text string, blobs []byte, NULL nil.
func (d *DB) Query(query string, args ...any) ([]map[string]any, error) {
	if err := tursodb.CheckSQL(query); err != nil {
		return nil, err
	}
	rows, err := d.conn().QueryContext(d.ctx, query, args...)
	if err != nil {
		return nil, err
	}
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
			rec[n] = plain(vals[i])
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// First returns the first row, or nil when there is none.
func (d *DB) First(query string, args ...any) (map[string]any, error) {
	rows, err := d.Query(query, args...)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

// Exec runs a statement and returns the number of rows it changed.
func (d *DB) Exec(query string, args ...any) (int64, error) {
	if d.tx != nil {
		if err := tursodb.CheckSQL(query); err != nil {
			return 0, err
		}
		res, err := d.tx.ExecContext(d.ctx, query, args...)
		if err != nil {
			return 0, err
		}
		return res.RowsAffected()
	}

	if tursodb.AddsData(query) {
		if err := d.checkQuota(); err != nil {
			return 0, err
		}
	}
	results, err := d.db.Run(d.ctx, query, args, d.actor.Source)
	if err != nil {
		return 0, err
	}
	var n int64
	for _, r := range results {
		n += r.RowsAffected
	}
	return n, nil
}

// Select reads rows from a table.
func (d *DB) Select(table string, q Query) ([]map[string]any, error) {
	query, err := DataQuery(q)
	if err != nil {
		return nil, err
	}
	rows, _, err := d.db.Select(d.ctx, table, query)
	return rows, err
}

// Insert adds rows to a table and returns them as stored.
func (d *DB) Insert(table string, rows ...map[string]any) ([]map[string]any, error) {
	if err := d.checkQuota(); err != nil {
		return nil, err
	}
	return d.db.Insert(d.ctx, table, rows, d.actor)
}

// Update sets values on the rows matching where and returns them.
func (d *DB) Update(table string, where Where, values map[string]any) ([]map[string]any, error) {
	if err := d.checkQuota(); err != nil {
		return nil, err
	}
	return d.db.Update(d.ctx, table, Filters(where), values, d.actor)
}

// Delete removes the rows matching where and returns them.
func (d *DB) Delete(table string, where Where) ([]map[string]any, error) {
	return d.db.Delete(d.ctx, table, Filters(where), d.actor)
}

func (d *DB) checkQuota() error {
	if d.quota == nil {
		return nil
	}
	return d.quota()
}

// DataQuery converts q for the data plane. It is used by the runtime.
func DataQuery(q Query) (tursodb.Query, error) {
	order, err := parseOrder(q.Order)
	return tursodb.Query{Columns: q.Columns, Filters: Filters(q.Where), Order: order, Limit: q.Limit, Offset: q.Offset}, err
}

// Filters converts where for the data plane. It is used by the runtime.
func Filters(where Where) []tursodb.Filter {
	keys := make([]string, 0, len(where))
	for k := range where {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	out := make([]tursodb.Filter, 0, len(keys))
	for _, k := range keys {
		if where[k] == nil {
			out = append(out, tursodb.Filter{Column: k, Op: "is", Value: "null"})
			continue
		}
		out = append(out, tursodb.Filter{Column: k, Op: "eq", Value: where[k]})
	}
	return out
}

func parseOrder(s string) ([]tursodb.Order, error) {
	var out []tursodb.Order
	for part := range strings.SplitSeq(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		col, dir, _ := strings.Cut(part, ".")
		switch strings.ToLower(dir) {
		case "", "asc":
			out = append(out, tursodb.Order{Column: col})
		case "desc":
			out = append(out, tursodb.Order{Column: col, Desc: true})
		default:
			return nil, errors.New("order must look like \"column\" or \"column.desc\"")
		}
	}
	return out, nil
}

func plain(v any) any {
	switch x := v.(type) {
	case time.Time:
		return x.UTC().Format(time.RFC3339Nano)
	case []byte:
		return append([]byte(nil), x...)
	}
	return v
}
