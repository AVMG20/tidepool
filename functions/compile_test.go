package functions

import (
	"context"
	"testing"

	"app/functions/tidepool"
)

// yaegi silently stops a function that assigns an arithmetic or unary
// expression to an element of a compiled map; prepare works around it.
func TestHooksCanAssignExpressionsToWriteValues(t *testing.T) {
	cases := map[string]struct {
		body string
		want any
	}{
		"binary":  {`a := num(w.New["q"]); w.New["v"] = a * 3`, 6.0},
		"unary":   {`a := num(w.New["q"]); w.New["v"] = -a`, -2.0},
		"not":     {`a := true; w.New["v"] = !a`, false},
		"concat":  {`a := "x"; w.New["v"] = a + "y"`, "xy"},
		"several": {`a := 2.0; var x int; w.New["v"], x = a*3, 1; _ = x`, 6.0},
	}
	for name, tc := range cases {
		p, err := compile("package main\n\nimport \"tidepool\"\n\nfunc Hook(ctx *tidepool.Context, w *tidepool.Write) error {\n\t" + tc.body + "\n\tw.New[\"after\"] = true\n\treturn nil\n}\n\nfunc num(v any) float64 { f, _ := v.(float64); return f }\n")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		w := &tidepool.Write{New: map[string]any{"q": 2.0}}
		if _, err, _ := p.call(context.Background(), entryHook, slot{ctx: tidepool.NewContext(tidepool.Options{}), write: w}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if w.New["v"] != tc.want || w.New["after"] != true {
			t.Errorf("%s: got %v", name, w.New)
		}
	}
}

func TestBuildErrorsKeepTheirPositions(t *testing.T) {
	err := Check("package main\n\nimport \"tidepool\"\n\nfunc Hook(ctx *tidepool.Context, w *tidepool.Write) error {\n\tw.New[\"a\"] = 1 + 1\n\treturn undefined\n}\n", false, true, false)
	if err == nil || err.Error()[:3] != "7:9" {
		t.Fatalf("want an error at 7:9, got %v", err)
	}
}
