package restapi

import (
	"reflect"
	"testing"
)

func TestInListsHonourQuotesAndEscapes(t *testing.T) {
	cases := map[string][]any{
		`a,b, c`:                  {"a", "b", "c"},
		`"a,b",c`:                 {"a,b", "c"},
		`"say \"hi\", ok", plain`: {`say "hi", ok`, "plain"},
		`"back\\slash"`:           {`back\slash`},
		`" padded "`:              {" padded "},
		`1,2`:                     {"1", "2"},
		``:                        {},
		`""`:                      {""},
	}
	for in, want := range cases {
		if got := List(in); !reflect.DeepEqual(got, want) {
			t.Errorf("List(%q) = %#v, want %#v", in, got, want)
		}
	}

	f, err := ParseFilter("title", `not.in.("a,b","c\"d")`)
	if err != nil || f.Op != "not.in" || !reflect.DeepEqual(f.Value, []any{"a,b", `c"d`}) {
		t.Fatalf("got %+v, %v", f, err)
	}
}
