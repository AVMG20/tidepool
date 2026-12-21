package restapi

import (
	"fmt"
	"net/url"
	"strings"

	"app/tursodb"
)

const (
	maxEmbeds = 10
	maxDepth  = 3
)

// Select reads "id,title,author:users!author_id(name)" into columns and the
// related tables in it. Nothing selects every column.
func Select(s string) ([]string, []tursodb.Embed, error) {
	items, err := split(s)
	if err != nil {
		return nil, nil, err
	}
	left := maxEmbeds
	return selected(items, 1, &left)
}

func selected(items []string, depth int, left *int) (cols []string, embeds []tursodb.Embed, err error) {
	for _, item := range items {
		head, inner, related := strings.Cut(item, "(")
		if !related {
			cols = append(cols, item)
			continue
		}
		if *left--; *left < 0 || depth > maxDepth {
			return nil, nil, fmt.Errorf("%w: select takes at most %d related tables, nested %d deep", tursodb.ErrInvalid, maxEmbeds, maxDepth)
		}
		e, err := embed(head)
		if err != nil {
			return nil, nil, err
		}
		inner = strings.TrimSpace(strings.TrimSuffix(inner, ")"))
		if e.Count = inner == "count"; !e.Count {
			nested, err := split(inner)
			if err != nil {
				return nil, nil, err
			}
			if e.Query.Columns, e.Query.Embeds, err = selected(nested, depth+1, left); err != nil {
				return nil, nil, err
			}
		}
		embeds = append(embeds, e)
	}
	return cols, embeds, nil
}

// embed reads the part before the parentheses: name:table!key!inner.
func embed(head string) (tursodb.Embed, error) {
	name, target, renamed := strings.Cut(head, ":")
	if !renamed {
		target = head
	}
	parts := strings.Split(target, "!")
	e := tursodb.Embed{Table: strings.TrimSpace(parts[0])}
	e.Name = e.Table
	if renamed {
		e.Name = strings.TrimSpace(name)
	}
	if e.Name == "" || e.Table == "" {
		return e, fmt.Errorf("%w: select related rows as table(columns) or name:table(columns), not %q", tursodb.ErrInvalid, head+"(...)")
	}
	for _, hint := range parts[1:] {
		switch hint = strings.TrimSpace(hint); {
		case hint == "inner":
			e.Inner = true
		case hint == "left":
		case hint != "" && e.Key == "":
			e.Key = hint
		default:
			return e, fmt.Errorf("%w: unexpected !%s in %q", tursodb.ErrInvalid, hint, head)
		}
	}
	return e, nil
}

// split cuts a select at the commas outside parentheses. Items with
// parentheses end in ")".
func split(s string) ([]string, error) {
	var items []string
	start, depth := 0, 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || (s[i] == ',' && depth == 0) {
			item := strings.TrimSpace(s[start:i])
			if depth != 0 || (strings.Contains(item, "(") && !strings.HasSuffix(item, ")")) {
				return nil, fmt.Errorf("%w: the parentheses in select=%s don't match", tursodb.ErrInvalid, s)
			}
			if item != "" {
				items = append(items, item)
			}
			start = i + 1
			continue
		}
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth--; depth < 0 {
				return nil, fmt.Errorf("%w: the parentheses in select=%s don't match", tursodb.ErrInvalid, s)
			}
		}
	}
	return items, nil
}

// find splits a dotted name such as "comments.author.name" into the related
// query it is about and the column there. A name without a selected relation
// is a column of q itself.
func find(q *tursodb.Query, name string) (*tursodb.Query, string) {
	for {
		prefix, rest, dotted := strings.Cut(name, ".")
		i := indexEmbed(q, prefix)
		if !dotted || i < 0 {
			return q, name
		}
		q, name = &q.Embeds[i].Query, rest
	}
}

func indexEmbed(q *tursodb.Query, name string) int {
	for i := range q.Embeds {
		if q.Embeds[i].Name == name {
			return i
		}
	}
	return -1
}

// Nest reads the related tables in q's columns, and moves the filters and
// orders on them ("comments.approved") there.
func Nest(q *tursodb.Query) error {
	var items []string
	for _, c := range q.Columns {
		parts := []string{c}
		if strings.Contains(c, "(") {
			var err error
			if parts, err = split(c); err != nil {
				return err
			}
		}
		items = append(items, parts...)
	}
	var err error
	left := maxEmbeds
	if q.Columns, q.Embeds, err = selected(items, 1, &left); err != nil {
		return err
	}
	filters, order := q.Filters, q.Order
	q.Filters, q.Order = nil, nil
	for _, f := range filters {
		if err := addFilter(q, f); err != nil {
			return err
		}
	}
	for _, o := range order {
		target, column := find(q, o.Column)
		o.Column = column
		target.Order = append(target.Order, o)
	}
	return nil
}

// addFilter adds a filter to the query its name is about. On a relation
// itself, comments=is.null keeps the rows without comments and
// comments=not.is.null those with.
func addFilter(q *tursodb.Query, f tursodb.Filter) error {
	target, column := find(q, f.Column)
	i := indexEmbed(target, column)
	if i < 0 {
		f.Column = column
		target.Filters = append(target.Filters, f)
		return nil
	}
	null := f.Value == nil || f.Value == "null"
	switch {
	case null && f.Op == "is":
		target.Embeds[i].Missing = true
	case null && f.Op == "not.is":
		target.Embeds[i].Inner = true
	default:
		return fmt.Errorf("%w: %s holds related rows: filter it with is.null or not.is.null, or on one of its columns like %s.id", tursodb.ErrInvalid, f.Column, f.Column)
	}
	return nil
}

// page reads order, limit and offset for q, or for the relation that prefix
// ("comments.") names.
func page(q *tursodb.Query, params url.Values, prefix string) error {
	var err error
	if q.Order, err = Order(params.Get(prefix + "order")); err != nil {
		return err
	}
	if q.Limit, err = whole(params, prefix+"limit"); err != nil {
		return err
	}
	if q.Offset, err = whole(params, prefix+"offset"); err != nil {
		return err
	}
	if prefix != "" && q.Limit == 0 && params.Get(prefix+"limit") != "" {
		return fmt.Errorf("%w: %slimit must be at least 1", tursodb.ErrInvalid, prefix)
	}
	for i := range q.Embeds {
		if err := page(&q.Embeds[i].Query, params, prefix+q.Embeds[i].Name+"."); err != nil {
			return err
		}
	}
	return nil
}

// paging names the order, limit and offset parameters of q's relations.
func paging(q tursodb.Query, prefix string) []string {
	var names []string
	for _, e := range q.Embeds {
		p := prefix + e.Name + "."
		names = append(names, p+"order", p+"limit", p+"offset")
		names = append(names, paging(e.Query, p)...)
	}
	return names
}
