// Package restapi parses PostgREST-style query strings, such as
// ?select=id,title&order=created_at.desc&limit=20&done=eq.false, into
// tursodb queries.
package restapi

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"app/tursodb"
)

// Reserved are the query parameters that are not column filters.
var Reserved = []string{"select", "order", "limit", "offset", "count", "apikey"}

var ops = []string{"eq", "neq", "gt", "gte", "lt", "lte", "like", "ilike", "is", "in"}

// Parse reads select, order, limit, offset, count=exact and column filters.
// Parameters named in skip are ignored, as are the Reserved ones.
func Parse(params url.Values, skip ...string) (tursodb.Query, error) {
	var q tursodb.Query
	var err error

	q.Columns = Select(params.Get("select"))
	if q.Order, err = Order(params.Get("order")); err != nil {
		return q, err
	}
	if q.Limit, err = number(params, "limit"); err != nil {
		return q, err
	}
	if q.Offset, err = number(params, "offset"); err != nil {
		return q, err
	}
	q.Count = params.Get("count") == "exact"
	q.Filters, err = Filters(params, skip...)
	return q, err
}

// Select splits "a,b" into columns; "*" or nothing selects every column.
func Select(s string) []string {
	var cols []string
	for _, c := range strings.Split(s, ",") {
		if c = strings.TrimSpace(c); c != "" && c != "*" {
			cols = append(cols, c)
		}
	}
	return cols
}

// Order reads "col.desc,col2" (asc, desc, nullsfirst and nullslast modifiers).
func Order(s string) ([]tursodb.Order, error) {
	var out []tursodb.Order
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		fields := strings.Split(part, ".")
		o := tursodb.Order{Column: fields[0]}
		for _, mod := range fields[1:] {
			switch mod {
			case "asc", "nullsfirst", "nullslast":
			case "desc":
				o.Desc = true
			default:
				return nil, fmt.Errorf("%w: unknown order modifier %q in %q", tursodb.ErrInvalid, mod, part)
			}
		}
		out = append(out, o)
	}
	return out, nil
}

// Filters reads every column=op.value parameter, in column order.
func Filters(params url.Values, skip ...string) ([]tursodb.Filter, error) {
	keys := make([]string, 0, len(params))
	for k := range params {
		if !slices.Contains(Reserved, k) && !slices.Contains(skip, k) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)

	var out []tursodb.Filter
	for _, k := range keys {
		for _, v := range params[k] {
			f, err := ParseFilter(k, v)
			if err != nil {
				return nil, err
			}
			out = append(out, f)
		}
	}
	return out, nil
}

// ParseFilter reads one filter expression such as "eq.5", "not.in.(1,2)",
// "is.null" or "ilike.*tide*" for column.
func ParseFilter(column, expr string) (tursodb.Filter, error) {
	op, value, ok := strings.Cut(expr, ".")
	negate := false
	if ok && op == "not" {
		negate = true
		op, value, ok = strings.Cut(value, ".")
	}
	if !ok || !slices.Contains(ops, op) {
		return tursodb.Filter{}, fmt.Errorf("%w: filter %s=%s must look like op.value with op one of %s (optionally prefixed with not.)", tursodb.ErrInvalid, column, expr, strings.Join(ops, ", "))
	}

	f := tursodb.Filter{Column: column, Op: op, Value: value}
	if op == "in" {
		if !strings.HasPrefix(value, "(") || !strings.HasSuffix(value, ")") {
			return f, fmt.Errorf("%w: in filters look like in.(a,b,c)", tursodb.ErrInvalid)
		}
		f.Value = List(value[1 : len(value)-1])
	}
	if negate {
		f.Op = "not." + op
	}
	return f, nil
}

// Coerce turns filter values sent as text into numbers for numeric columns,
// so they compare as numbers.
func Coerce(t *tursodb.Table, filters []tursodb.Filter) {
	for i, f := range filters {
		c := t.Column(f.Column)
		if c == nil {
			continue
		}
		switch v := f.Value.(type) {
		case string:
			filters[i].Value = coerce(c.Kind, v)
		case []any:
			for j, e := range v {
				if s, ok := e.(string); ok {
					v[j] = coerce(c.Kind, s)
				}
			}
		}
	}
}

func coerce(kind tursodb.Kind, s string) any {
	switch kind {
	case tursodb.KindInteger:
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n
		}
		fallthrough
	case tursodb.KindReal, tursodb.KindNumeric:
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return f
		}
	}
	return s
}

// List splits the inside of in.(...), a,b,"c,d", into values. Double quotes
// keep commas and spaces, and a backslash escapes the next character (\" or
// \\), as PostgREST clients send them.
func List(s string) []any {
	out := []any{}
	if strings.TrimSpace(s) == "" {
		return out
	}
	var cur strings.Builder
	quoted, wasQuoted := false, false
	flush := func() {
		v := cur.String()
		if !wasQuoted {
			v = strings.TrimSpace(v)
		}
		out = append(out, v)
		cur.Reset()
		wasQuoted = false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
		case c == '"':
			quoted = !quoted
			wasQuoted = true
		case c == ',' && !quoted:
			flush()
		case !quoted && wasQuoted && (c == ' ' || c == '\t'):
		default:
			cur.WriteByte(c)
		}
	}
	flush()
	return out
}

func number(params url.Values, name string) (int, error) {
	v := params.Get(name)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%w: %s must be a non-negative whole number", tursodb.ErrInvalid, name)
	}
	return n, nil
}
