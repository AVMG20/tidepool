package realtime

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"app/restapi"
)

// filter is a subscription's "column=op.value" condition, applied to a
// change's record and old record.
type filter struct {
	column string
	op     string
	value  string
	list   []string
}

func parseFilter(s string) (*filter, error) {
	if s == "" {
		return nil, nil
	}
	column, rest, ok := strings.Cut(s, "=")
	op, value, ok2 := strings.Cut(rest, ".")
	if !ok || !ok2 || column == "" {
		return nil, fmt.Errorf("filter %q must look like column=eq.value", s)
	}

	f := &filter{column: column, op: op, value: value}
	switch op {
	case "eq", "neq", "gt", "gte", "lt", "lte":
	case "in":
		for _, v := range restapi.List(strings.TrimSuffix(strings.TrimPrefix(value, "("), ")")) {
			f.list = append(f.list, v.(string))
		}
	default:
		return nil, fmt.Errorf("filter operator %q must be eq, neq, gt, gte, lt, lte or in", op)
	}
	return f, nil
}

// same compares a record value with a filter value as the REST filters do:
// numbers by value, and booleans also as 1 and 0.
func same(got, want string) bool {
	if got == want {
		return true
	}
	if b, ok := map[string]string{"true": "1", "false": "0"}[got]; ok {
		return b == want || strings.EqualFold(got, want)
	}
	a, errA := strconv.ParseFloat(got, 64)
	w, errW := strconv.ParseFloat(want, 64)
	return errA == nil && errW == nil && a == w
}

func (f *filter) match(record map[string]any) bool {
	if record == nil {
		return false
	}
	v, ok := record[f.column]
	if !ok {
		return false
	}
	got := "null"
	switch x := v.(type) {
	case nil:
	case bool:
		got = "false"
		if x {
			got = "true"
		}
	case []byte:
		got = string(x)
	case json.RawMessage:
		got = string(x)
	default:
		got = fmt.Sprint(v)
	}

	switch f.op {
	case "eq":
		return same(got, f.value)
	case "neq":
		return !same(got, f.value)
	case "in":
		return slices.ContainsFunc(f.list, func(want string) bool { return same(got, want) })
	}

	a, errA := strconv.ParseFloat(got, 64)
	b, errB := strconv.ParseFloat(f.value, 64)
	cmp := strings.Compare(got, f.value)
	if errA == nil && errB == nil {
		cmp = 0
		if a < b {
			cmp = -1
		} else if a > b {
			cmp = 1
		}
	}
	switch f.op {
	case "gt":
		return cmp > 0
	case "gte":
		return cmp >= 0
	case "lt":
		return cmp < 0
	}
	return cmp <= 0
}
