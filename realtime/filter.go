package realtime

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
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
		for v := range strings.SplitSeq(strings.Trim(value, "()"), ",") {
			f.list = append(f.list, strings.Trim(strings.TrimSpace(v), `"`))
		}
	default:
		return nil, fmt.Errorf("filter operator %q must be eq, neq, gt, gte, lt, lte or in", op)
	}
	return f, nil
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
	if v != nil {
		got = fmt.Sprint(v)
	}

	switch f.op {
	case "eq":
		return got == f.value
	case "neq":
		return got != f.value
	case "in":
		return slices.Contains(f.list, got)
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
