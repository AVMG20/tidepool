package tursodb

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// The related rows one response may hold, counting a row each time it appears.
const (
	MaxRelated      = 10000
	maxRelatedBytes = 20 << 20
)

// Embed asks for the rows related to each selected row through a foreign
// key, returned under Name: a list, or one row (or nil) when the foreign key
// allows no more.
type Embed struct {
	Name    string
	Table   string // the related table, or the foreign key column that points to it
	Key     string // picks between foreign keys: its column, or a many-to-many's table
	Count   bool   // return [{"count": n}] instead of the rows
	Inner   bool   // leave out rows without related rows
	Missing bool   // only keep rows without related rows

	// Query narrows the related rows; Limit and Offset apply per row.
	Query Query
}

// plan is a Query checked against the schema and the actor's access, with
// its related tables.
type plan struct {
	Query
	table     *Table
	columns   []string // the columns to return, nil for all
	order     []string
	where     string
	args      []any
	relations []relation
}

// relation is an Embed resolved to the foreign key behind it: rows of the
// related plan whose to equals the row's from. Many-to-many relations match
// from and to through a row of the via table instead.
type relation struct {
	*plan
	name             string
	count            bool
	from, to         string
	many             bool
	via              *plan
	viaFrom, viaInto string
}

// plan checks q, which reads the rows of t in scope.
func (d *DB) plan(ctx context.Context, t *Table, q Query, scope Scope) (*plan, error) {
	p := &plan{Query: q, table: t}
	if !slices.Contains(q.Columns, "*") && len(q.Columns)+len(q.Embeds) > 0 {
		p.columns = append([]string{}, q.Columns...)
	} else if q.Actor.IsClient() && len(t.HiddenColumns()) > 0 {
		p.columns = t.columnNames(q.Actor)
	}
	for _, c := range slices.Concat(p.columns, q.Columns) {
		if c == "*" {
			continue
		}
		if err := visible(t, q.Actor, c); err != nil {
			return nil, err
		}
	}
	for _, o := range q.Order {
		if visible(t, q.Actor, o.Column) != nil {
			return nil, fmt.Errorf("%w: cannot order by unknown column %q%s", ErrInvalid, o.Column, suggest(o.Column, t.columnNames(q.Actor), "columns"))
		}
		dir := " ASC"
		if o.Desc {
			dir = " DESC"
		}
		p.order = append(p.order, quote(o.Column)+dir)
	}

	var err error
	if p.where, p.args, err = whereSQL(t, q.Actor, q.Filters, scope); err != nil {
		return nil, err
	}

	taken := p.columns
	if taken == nil {
		taken = t.columnNames(q.Actor)
	}
	for _, e := range q.Embeds {
		if slices.Contains(taken, e.Name) {
			return nil, fmt.Errorf("%w: %q is selected twice; rename the related rows, like name:%s(...)", ErrInvalid, e.Name, e.Table)
		}
		taken = append(slices.Clone(taken), e.Name)

		r, err := d.relate(ctx, t, e, q.Actor)
		if err != nil {
			return nil, err
		}
		p.relations = append(p.relations, r)
		if e.Inner {
			p.and(r.exists())
		}
		if e.Missing {
			expr, args := r.exists()
			p.and("("+quote(r.from)+" IS NULL OR NOT "+expr+")", args)
		}
	}
	return p, nil
}

// scoped is plan with the actor's read scope of t.
func (d *DB) scoped(ctx context.Context, t *Table, q Query) (*plan, error) {
	scope, err := d.ReadScope(ctx, t, q.Actor)
	if err != nil {
		return nil, err
	}
	return d.plan(ctx, t, q, scope)
}

func (p *plan) and(expr string, args []any) {
	if p.where == "" {
		p.where = " WHERE " + expr
	} else {
		p.where += " AND " + expr
	}
	p.args = append(p.args, args...)
}

// selectSQL lists the plan's columns, and the keys its relations match on.
// The + keeps those as they are stored, where the driver would convert a
// datetime.
func (p *plan) selectSQL() string {
	var cols []string
	if p.columns == nil {
		cols = append(cols, quote(p.table.Name)+".*")
	}
	for _, c := range p.columns {
		cols = append(cols, quote(c))
	}
	for i, r := range p.relations {
		cols = append(cols, "+"+quote(r.from)+" AS "+keyColumn(i))
	}
	return strings.Join(cols, ", ")
}

func keyColumn(relation int) string {
	return "_tp_key" + strconv.Itoa(relation)
}

// exists is the condition that a row has related rows. NULLs are left out of
// the lists, as they would make NOT IN match nothing.
func (r relation) exists() (string, []any) {
	list := func(p *plan, column, expr string, args []any) (string, []any) {
		in := plan{where: p.where, args: slices.Clone(p.args)}
		in.and(quote(column)+" IS NOT NULL", nil)
		if expr != "" {
			in.and(expr, args)
		}
		return "(SELECT " + quote(column) + " FROM " + quote(p.table.Name) + in.where + ")", in.args
	}
	rows, args := list(r.plan, r.to, "", nil)
	if r.via != nil {
		rows, args = list(r.via, r.viaFrom, quote(r.viaInto)+" IN "+rows, args)
	}
	return quote(r.from) + " IN " + rows, args
}

// relate finds the foreign key an Embed follows. Only keys whose columns the
// actor may see count.
func (d *DB) relate(ctx context.Context, t *Table, e Embed, actor Actor) (relation, error) {
	r := relation{name: e.Name, count: e.Count}
	fail := func(format string, args ...any) (relation, error) {
		return r, fmt.Errorf("%w: cannot select %s(...) from %s: %s", ErrInvalid, e.Table, t.Name, fmt.Sprintf(format, args...))
	}

	target := e.Table
	column := t.Column(target)
	if column != nil && visible(t, actor, target) == nil && column.References != nil {
		target = column.References.Table
	} else {
		column = nil
	}
	other, err := d.Schema(ctx, target)
	if err != nil {
		return fail("%s", strings.TrimPrefix(err.Error(), ErrNotFound.Error()+": "))
	}

	var found []relation
	var hints []string
	add := func(from, to, key string, many bool) {
		if (e.Key == "" || e.Key == key) && visible(t, actor, from) == nil && visible(other, actor, to) == nil {
			found = append(found, relation{name: e.Name, count: e.Count, from: from, to: to, many: many})
			hints = append(hints, e.Table+"!"+key+"(...)")
		}
	}
	self := t.Name == other.Name
	for _, c := range t.Columns {
		if key := c.pointsTo(other); key != "" && (column == nil && !self || column != nil && c.Name == column.Name) {
			add(c.Name, key, c.Name, false)
		}
	}
	if column == nil {
		for _, c := range other.Columns {
			if key := c.pointsTo(t); key != "" {
				add(key, c.Name, c.Name, !uniqueColumn(other, c.Name))
			}
		}
	}
	if len(found) == 0 && column == nil {
		if found, hints, err = d.throughTables(ctx, t, other, e, actor); err != nil {
			return r, err
		}
	}

	switch len(found) {
	case 0:
		if e.Key != "" {
			return fail("no foreign key matches !%s", e.Key)
		}
		return fail("no foreign key links the two tables; add a column to one that references the other")
	case 1:
		r = found[0]
	default:
		return fail("more than one foreign key links them, so pick one: %s", strings.Join(hints, " or "))
	}
	if e.Count && !r.many {
		return fail("it is one row, so there is nothing to count")
	}

	e.Query.Actor = actor
	r.plan, err = d.scoped(ctx, other, e.Query)
	return r, err
}

// throughTables finds the many-to-many relations of t and other: tables with
// a foreign key to each.
func (d *DB) throughTables(ctx context.Context, t, other *Table, e Embed, actor Actor) (found []relation, hints []string, err error) {
	refs, err := d.referencing(ctx, t.Name)
	if err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{other.Name: true}
	for _, ref := range refs {
		if seen[ref.table] {
			continue
		}
		seen[ref.table] = true
		via, err := d.Schema(ctx, ref.table)
		if err != nil {
			return nil, nil, err
		}
		for _, a := range via.Columns {
			from := a.pointsTo(t)
			if from == "" || visible(via, actor, a.Name) != nil || visible(t, actor, from) != nil {
				continue
			}
			for _, b := range via.Columns {
				to := b.pointsTo(other)
				if to == "" || a.Name == b.Name || visible(via, actor, b.Name) != nil || visible(other, actor, to) != nil {
					continue
				}
				// Within one table, like friends, only the column that leads
				// to the related row tells the two directions apart.
				if e.Key != "" && e.Key != via.Name && e.Key != b.Name && (e.Key != a.Name || t.Name == other.Name) {
					continue
				}
				p, err := d.scoped(ctx, via, Query{Columns: []string{a.Name, b.Name}, Actor: actor})
				if err != nil {
					return nil, nil, err
				}
				found = append(found, relation{name: e.Name, count: e.Count, from: from, to: to, many: true, via: p, viaFrom: a.Name, viaInto: b.Name})
			}
		}
	}
	for _, r := range found {
		key := r.via.table.Name
		for _, o := range found {
			if o.via.table.Name != key || o.viaFrom == r.viaFrom && o.viaInto == r.viaInto {
				continue
			}
			if key = r.viaInto; o.viaInto == r.viaInto {
				key = r.viaFrom
			}
			break
		}
		hints = append(hints, e.Table+"!"+key+"(...)")
	}
	return found, hints, nil
}

// pointsTo is the column of t that c's foreign key references, or "" when it
// has none. Keys of more than one column can't be followed by one column.
func (c Column) pointsTo(t *Table) string {
	r := c.References
	if r == nil || r.composite || !strings.EqualFold(r.Table, t.Name) {
		return ""
	}
	if r.Column != "" {
		// Turso lists the referenced column in lower case.
		for _, to := range t.Columns {
			if strings.EqualFold(to.Name, r.Column) {
				return to.Name
			}
		}
		return ""
	}
	if pk := t.PrimaryKey(); len(pk) == 1 {
		return pk[0]
	}
	return ""
}

func uniqueColumn(t *Table, column string) bool {
	return uniqueIndex(t, column) || slices.Equal(t.PrimaryKey(), []string{column})
}

// budget is what is left of the related rows a response may hold.
type budget struct{ rows, bytes int }

func (b *budget) take(rows, bytes int) error {
	b.rows -= rows
	b.bytes -= bytes
	if b.rows < 0 || b.bytes < 0 {
		return fmt.Errorf("%w: there are more than %d related rows, or %d MB of them; select fewer rows or columns, or limit the related rows of each", ErrInvalid, MaxRelated, maxRelatedBytes>>20)
	}
	return nil
}

// embed adds the related rows to the plan's rows.
func (d *DB) embed(ctx context.Context, p *plan, rows []map[string]any) error {
	uses := make([]int, len(rows))
	for i := range uses {
		uses[i] = 1
	}
	return d.embedIn(ctx, p, rows, uses, &budget{rows: MaxRelated, bytes: maxRelatedBytes})
}

// embedIn is embed for rows that each appear uses times in the response.
func (d *DB) embedIn(ctx context.Context, p *plan, rows []map[string]any, uses []int, left *budget) error {
	for i, r := range p.relations {
		var keys []any
		var keyUses []int
		index := map[string]int{}
		groupOf := make([]int, len(rows))
		for j, row := range rows {
			key := row[keyColumn(i)]
			delete(row, keyColumn(i))
			id := fmt.Sprintf("%T %v", key, key)
			k, ok := index[id]
			if !ok {
				k = len(keys)
				index[id] = k
				keys, keyUses = append(keys, key), append(keyUses, 0)
			}
			keyUses[k] += uses[j]
			groupOf[j] = k
		}

		groups, err := d.related(ctx, r, keys, keyUses, left)
		if err != nil {
			return err
		}
		for j, row := range rows {
			group := groups[groupOf[j]]
			switch {
			case r.many && len(group) > 0:
				row[r.name] = group
			case r.count:
				row[r.name] = []map[string]any{{"count": 0}}
			case r.many:
				row[r.name] = []map[string]any{}
			case len(group) > 0:
				row[r.name] = group[0]
			default:
				row[r.name] = nil
			}
		}
	}
	return nil
}

// related reads the rows that belong to each key. It joins them to a list of
// the keys, which Turso does far faster than IN (...).
func (d *DB) related(ctx context.Context, r relation, keys []any, uses []int, left *budget) ([][]map[string]any, error) {
	groups := make([][]map[string]any, len(keys))
	if len(keys) == 0 {
		return groups, nil
	}
	values := make([]string, len(keys))
	for i := range keys {
		values[i] = "(" + strconv.Itoa(i) + ",?)"
	}
	with := "WITH _tp_keys(_tp_i, _tp_v) AS (VALUES " + strings.Join(values, ",") + ")"
	args := keys
	from := " FROM _tp_keys"
	if r.via != nil {
		with += ", _tp_links(_tp_i, _tp_v) AS (SELECT DISTINCT _tp_i, " + quote(r.viaInto) + from + " JOIN " + quote(r.via.table.Name) + " ON " + quote(r.viaFrom) + " = _tp_v" + r.via.where + ")"
		args = append(args, r.via.args...)
		from = " FROM _tp_links"
	}
	from += " JOIN " + quote(r.table.Name) + " ON " + quote(r.to) + " = _tp_v" + r.where
	args = append(args, r.args...)

	rowid := quote(r.table.Name) + ".rowid"
	order := strings.Join(append(slices.Clone(r.order), rowid), ", ")
	if r.many && !r.count && (r.Limit > 0 || r.Offset > 0) {
		with += ", _tp_page(_tp_i, _tp_row, _tp_n) AS (SELECT _tp_i, " + rowid + ", ROW_NUMBER() OVER (PARTITION BY _tp_i ORDER BY " + order + ")" + from + ")"
		from = " FROM _tp_page JOIN " + quote(r.table.Name) + " ON " + rowid + " = _tp_row WHERE _tp_n > ?"
		args = append(args, r.Offset)
		if r.Limit > 0 {
			from += " AND _tp_n - ? <= ?"
			args = append(args, r.Offset, r.Limit)
		}
		order = "_tp_n"
	}
	stmt := "SELECT _tp_i, " + r.selectSQL() + from
	if r.count {
		stmt = "SELECT _tp_i, COUNT(*) AS count" + from + " GROUP BY _tp_i"
	} else if r.many {
		stmt += " ORDER BY " + order
	}

	res, err := d.reader(ctx).QueryContext(ctx, with+" "+stmt, args...)
	if err != nil {
		return nil, err
	}
	var rows []map[string]any
	var rowUses []int
	err = eachRecord(res, r.table, func(row map[string]any, size int) error {
		i := row["_tp_i"].(int64)
		delete(row, "_tp_i")
		groups[i] = append(groups[i], row)
		if r.count {
			return nil
		}
		rows, rowUses = append(rows, row), append(rowUses, uses[i])
		return left.take(uses[i], uses[i]*size)
	})
	if err != nil || r.count {
		return groups, err
	}
	return groups, d.embedIn(ctx, r.plan, rows, rowUses, left)
}

// Returning prepares the response of a write: it checks the columns and
// related rows of q before anything is written, and returns a function that
// picks them from the written rows.
func (d *DB) Returning(ctx context.Context, table string, q Query) (func([]map[string]any) ([]map[string]any, error), error) {
	t, err := d.Schema(ctx, table)
	if err != nil {
		return nil, err
	}
	// The rows are the writer's own, so only their related rows are scoped.
	p, err := d.plan(ctx, t, q, nil)
	if err != nil {
		return nil, err
	}
	return func(rows []map[string]any) ([]map[string]any, error) {
		if p.columns == nil && len(p.relations) == 0 {
			return rows, nil
		}
		out := make([]map[string]any, len(rows))
		for i, row := range rows {
			out[i] = map[string]any{}
			for name, v := range row {
				if p.columns == nil || slices.Contains(p.columns, name) {
					out[i][name] = v
				}
			}
			for k, r := range p.relations {
				out[i][keyColumn(k)] = row[r.from]
			}
		}
		if err := d.embed(ctx, p, out); err != nil {
			return nil, fmt.Errorf("the write succeeded, but its related rows could not be read: %w", err)
		}
		return out, nil
	}, nil
}
