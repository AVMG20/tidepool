package tursodb

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// A read scope is what a client (the anon key or an end user) may read,
// update and delete in a table. Hooks only run on writes, so reads are
// scoped by the table's owner column and by before_select read hooks, which
// add simple column filters. Being plain filters, a scope applies both in
// SQL (REST reads, and the rows updates and deletes match) and in memory
// (realtime changes). Trusted callers (the service role, the dashboard,
// MCP with a service key, functions) are never scoped.

// Scope is a client's read scope. A row is in scope when it matches every
// group, and it matches a group when any of the group's filters matches it.
type Scope [][]Filter

// ScopeOps are the operators a scope's filters may use.
var ScopeOps = []string{"eq", "neq", "gt", "gte", "lt", "lte", "in", "is"}

// Read is a client's read of a table, passed to read hooks. A hook narrows
// it by appending groups to Scope, or denies it by returning an error
// (a *RejectedError keeps its status and message).
type Read struct {
	Project string
	Table   *Table
	Actor   Actor
	Scope   Scope
}

// ReadHook runs for every client read of a table, see Read.
type ReadHook func(ctx context.Context, r *Read) error

// OnRead registers a hook that scopes every client read. Register hooks at
// startup.
func (m *Manager) OnRead(h ReadHook) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.readers = append(m.readers, h)
}

func (m *Manager) readHooks() []ReadHook {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]ReadHook(nil), m.readers...)
}

// Owner returns the table's owner column, or nil.
func (t *Table) Owner() *Column {
	for i := range t.Columns {
		if t.Columns[i].Owner {
			return &t.Columns[i]
		}
	}
	return nil
}

// ReadScope returns the rows actor may read from t: nil for trusted actors;
// for clients, the owner column's rows of the signed-in user (none for the
// anon key) and whatever the read hooks allow. A hook that rejects or fails
// denies the read.
func (d *DB) ReadScope(ctx context.Context, t *Table, actor Actor) (Scope, error) {
	if !actor.IsClient() {
		return nil, nil
	}
	var scope Scope
	if c := t.Owner(); c != nil {
		scope = append(scope, []Filter{ownerFilter(c, actor)})
	}
	r := &Read{Project: d.Ref, Table: t, Actor: actor}
	for _, h := range d.manager.readHooks() {
		if err := h(ctx, r); err != nil {
			return nil, err
		}
	}
	if err := r.Scope.Check(t); err != nil {
		return nil, err
	}
	return append(scope, r.Scope...), nil
}

// ownerFilter matches the rows of the actor's end user; the anon key, which
// has no user, matches none.
func ownerFilter(c *Column, actor Actor) Filter {
	if actor.UserID == "" {
		return Filter{Column: c.Name, Op: "in", Value: []any{}}
	}
	return Filter{Column: c.Name, Op: "eq", Value: actor.UserID}
}

// owned prepares a client's insert into a table with an owner column: the
// anon key may not insert, and an end user's rows belong to them.
func owned(t *Table, actor Actor, rec map[string]any) (map[string]any, error) {
	c := t.Owner()
	if c == nil || !actor.IsClient() {
		return rec, nil
	}
	if actor.UserID == "" {
		return nil, signIn(t)
	}
	out := make(map[string]any, len(rec)+1)
	for k, v := range rec {
		out[k] = v
	}
	out[c.Name] = actor.UserID
	return out, nil
}

// signIn refuses a write by the anon key to a table with an owner column.
func signIn(t *Table) error {
	if t.Owner() == nil {
		return nil
	}
	return &RejectedError{Status: http.StatusUnauthorized, Message: fmt.Sprintf("sign in to change %s: its rows belong to end users (owner column %s)", t.Name, t.Owner().Name)}
}

// Check reports a scope that names unknown columns or unsupported operators.
func (s Scope) Check(t *Table) error {
	for _, group := range s {
		for _, f := range group {
			if t.Column(f.Column) == nil {
				return fmt.Errorf("%w: read scope: column %q does not exist on %s%s", ErrInvalid, f.Column, t.Name, suggest(f.Column, t.columnNames(Actor{}), "columns"))
			}
			if !slices.Contains(ScopeOps, f.Op) {
				return fmt.Errorf("%w: read scope: operator %q on %s must be one of %s", ErrInvalid, f.Op, f.Column, strings.Join(ScopeOps, ", "))
			}
			if f.Op == "in" {
				if _, err := listValue(f.Value); err != nil {
					return err
				}
			}
			if f.Op == "is" && !slices.Contains([]string{"null", "<nil>", "true", "false"}, strings.ToLower(fmt.Sprint(f.Value))) {
				return fmt.Errorf("%w: read scope: is on %s takes nil, true or false", ErrInvalid, f.Column)
			}
		}
	}
	return nil
}

// Match reports whether a row is in scope.
func (s Scope) Match(rec map[string]any) bool {
	for _, group := range s {
		if !slices.ContainsFunc(group, func(f Filter) bool { return f.Match(rec) }) {
			return false
		}
	}
	return true
}

// Visible returns a committed change as a client with this scope may see
// it. A change of a row outside the scope is not visible. An update that
// moves a row out of the scope is visible with a nil Record, so the client
// can drop the row without learning its new values; one that moves a row
// into the scope has a nil OldRecord. Changes without records (raw SQL,
// schema changes) are visible as they are.
func (s Scope) Visible(c Change) (Change, bool) {
	if len(s) == 0 || (c.Record == nil && c.OldRecord == nil) {
		return c, true
	}
	inNew := c.Record != nil && s.Match(c.Record)
	inOld := c.OldRecord != nil && s.Match(c.OldRecord)
	if !inNew && !inOld {
		return c, false
	}
	if !inNew {
		c.Record = nil
	}
	if !inOld {
		c.OldRecord = nil
	}
	return c, true
}

// Match applies one of the ScopeOps filters to a row in memory, the way SQL
// would: NULL matches only "is null", numbers compare by value (booleans as
// 1 and 0), and other values as text.
func (f Filter) Match(rec map[string]any) bool {
	v, ok := rec[f.Column]
	if !ok {
		return false
	}
	switch f.Op {
	case "is":
		switch strings.ToLower(fmt.Sprint(f.Value)) {
		case "null", "<nil>":
			return v == nil
		case "true":
			n, ok := scalar(v)
			return ok && n == 1
		case "false":
			n, ok := scalar(v)
			return ok && n == 0
		}
		return false
	case "in":
		vals, _ := listValue(f.Value)
		return slices.ContainsFunc(vals, func(want any) bool {
			c, ok := compareValues(v, want)
			return ok && c == 0
		})
	}
	c, ok := compareValues(v, f.Value)
	if !ok {
		return false
	}
	switch f.Op {
	case "eq":
		return c == 0
	case "neq":
		return c != 0
	case "gt":
		return c > 0
	case "gte":
		return c >= 0
	case "lt":
		return c < 0
	case "lte":
		return c <= 0
	}
	return false
}

func compareValues(a, b any) (int, bool) {
	if a == nil || b == nil {
		return 0, false
	}
	x, xok := scalar(a)
	y, yok := scalar(b)
	if xok && !yok {
		y, yok = parseNumber(b)
	}
	if yok && !xok {
		x, xok = parseNumber(a)
	}
	if xok && yok {
		return cmp.Compare(x, y), true
	}
	return strings.Compare(textValue(a), textValue(b)), true
}

// scalar is a number or boolean as a float; strings are not parsed.
func scalar(v any) (float64, bool) {
	switch x := v.(type) {
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint8:
		return float64(x), true
	case uint16:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case float32:
		return float64(x), true
	case float64:
		return x, true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	}
	return 0, false
}

func parseNumber(v any) (float64, bool) {
	s, ok := v.(string)
	if !ok {
		return 0, false
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f, err == nil
}

func textValue(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	case json.RawMessage:
		return string(x)
	}
	return fmt.Sprint(v)
}

// checkOwner allows one owner column per table, of type text or uuid (end
// user ids are UUID strings).
func checkOwner(table string, defs []ColumnDef) error {
	var owners []string
	for _, def := range defs {
		if !def.Owner {
			continue
		}
		if def.Type != KindText && def.Type != KindUUID {
			return fmt.Errorf("%w: owner column %s must be text or uuid to hold end user ids, not %s", ErrInvalid, def.Name, def.Type)
		}
		owners = append(owners, def.Name)
	}
	if len(owners) > 1 {
		return fmt.Errorf("%w: %s can have one owner column, not %s", ErrInvalid, table, strings.Join(owners, " and "))
	}
	return nil
}
