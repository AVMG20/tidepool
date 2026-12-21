package realtime

import (
	"encoding/json"
	"testing"
)

func TestFiltersCompareLikeRESTFilters(t *testing.T) {
	cases := []struct {
		filter string
		record map[string]any
		want   bool
	}{
		{"id=eq.5", map[string]any{"id": int64(5)}, true},
		{"id=eq.5.0", map[string]any{"id": int64(5)}, true},
		{"price=gt.9", map[string]any{"price": 10.5}, true},
		{"price=lt.9", map[string]any{"price": 10.5}, false},
		{"done=eq.true", map[string]any{"done": true}, true},
		{"done=eq.1", map[string]any{"done": true}, true},
		{"done=eq.false", map[string]any{"done": true}, false},
		{"done=eq.nope", map[string]any{"done": false}, false},
		{"status=in.(open,closed)", map[string]any{"status": "open"}, true},
		{"id=in.(1,2)", map[string]any{"id": int64(3)}, false},
		{`tag=in.("a,b",c)`, map[string]any{"tag": "a,b"}, true},
		{"owner=eq.null", map[string]any{"owner": nil}, true},
		{"owner=neq.ada", map[string]any{"owner": "bob"}, true},
		{"meta=eq.{}", map[string]any{"meta": json.RawMessage("{}")}, true},
		{"missing=eq.1", map[string]any{"id": int64(1)}, false},
	}
	for _, c := range cases {
		f, err := parseFilter(c.filter)
		if err != nil {
			t.Fatal(err)
		}
		if got := f.match(c.record); got != c.want {
			t.Errorf("%s on %v: want %v, got %v", c.filter, c.record, c.want, got)
		}
	}
}
