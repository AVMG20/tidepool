package tursodb

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func shopDB(t *testing.T) (*DB, context.Context) {
	t.Helper()
	ctx := context.Background()
	m := NewManager(t.TempDir())
	t.Cleanup(m.Close)
	db, err := m.Create(ctx, "shop01")
	if err != nil {
		t.Fatal(err)
	}
	zero := "0"
	if _, err := db.CreateTable(ctx, TableDef{Name: "products", Columns: []ColumnDef{{Name: "name", Type: KindText}, {Name: "stock", Type: KindInteger, Default: &zero}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateTable(ctx, TableDef{Name: "orders", Columns: []ColumnDef{
		{Name: "product_id", Type: KindInteger, References: &Reference{Table: "products", OnDelete: "cascade"}},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Insert(ctx, "products", []map[string]any{{"name": "Mug"}, {"name": "Cap"}}, Actor{}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Insert(ctx, "orders", []map[string]any{{"product_id": 1}, {"product_id": 2}}, Actor{}); err != nil {
		t.Fatal(err)
	}
	return db, ctx
}

func TestForeignKeysAreEnforced(t *testing.T) {
	db, ctx := shopDB(t)

	if _, err := db.Insert(ctx, "orders", []map[string]any{{"product_id": 99}}, Actor{}); err == nil || !strings.Contains(err.Error(), "FOREIGN KEY") {
		t.Fatalf("an order for a missing product should fail, got %v", err)
	}
	if _, err := db.Delete(ctx, "products", []Filter{{Column: "id", Op: "eq", Value: 1}}, Actor{}); err != nil {
		t.Fatal(err)
	}
	if _, n, _ := db.Select(ctx, "orders", Query{Count: true}); n != 1 {
		t.Fatalf("deleting a product should cascade to its orders, %d left", n)
	}

	// Rebuilding the referenced table keeps the rows that point at it.
	if _, err := db.AlterColumn(ctx, "products", "name", ColumnDef{Name: "title", Type: KindText}); err != nil {
		t.Fatal(err)
	}
	if _, n, _ := db.Select(ctx, "orders", Query{Count: true}); n != 1 {
		t.Fatalf("a rebuild of products must not touch orders, %d left", n)
	}
	if _, err := db.Insert(ctx, "orders", []map[string]any{{"product_id": 98}}, Actor{}); err == nil {
		t.Fatal("foreign keys should still be enforced after a rebuild")
	}

	err := db.DropTable(ctx, "products")
	if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "orders.product_id") {
		t.Fatalf("dropping a referenced table should name the references, got %v", err)
	}
	if err := db.DropTable(ctx, "orders"); err != nil {
		t.Fatal(err)
	}
	if err := db.DropTable(ctx, "products"); err != nil {
		t.Fatal(err)
	}
}

func TestDefaultsSurviveRebuilds(t *testing.T) {
	db, ctx := shopDB(t)
	for range 3 {
		if _, err := db.AlterColumn(ctx, "products", "name", ColumnDef{Name: "name", Type: KindText, NotNull: false}); err != nil {
			t.Fatal(err)
		}
	}
	products, err := db.Table(ctx, "products")
	if err != nil {
		t.Fatal(err)
	}
	if d := products.Column("stock").Default; d == nil || *d != "0" {
		t.Fatalf("the default should stay 0, got %v", *d)
	}
}

func TestRebuildExplainsRowsThatDontFit(t *testing.T) {
	db, ctx := shopDB(t)
	_, err := db.AddColumn(ctx, "products", ColumnDef{Name: "sku", Type: KindText, NotNull: true, Unique: true})
	if !errors.Is(err, ErrInvalid) || strings.Contains(err.Error(), "_tp_rebuild") || !strings.Contains(err.Error(), "give the column a default") {
		t.Fatalf("want a hint about the default, got %v", err)
	}
}

func TestColumnDefTakesNumericDefaults(t *testing.T) {
	var def ColumnDef
	if err := json.Unmarshal([]byte(`{"name":"stock","type":"integer","default":0}`), &def); err != nil || def.Default == nil || *def.Default != "0" {
		t.Fatalf("want default 0, got %v %v", def.Default, err)
	}
	if err := json.Unmarshal([]byte(`{"default":true}`), &def); err != nil || *def.Default != "true" || def.Name != "stock" {
		t.Fatalf("want default true on the same column, got %+v %v", def, err)
	}
	if err := json.Unmarshal([]byte(`{"default":[1]}`), &def); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an array default should be refused, got %v", err)
	}
}

func TestUnknownNamesGetSuggestions(t *testing.T) {
	db, ctx := shopDB(t)
	if _, err := db.Table(ctx, "order"); err == nil || !strings.Contains(err.Error(), `did you mean "orders"?`) {
		t.Fatalf("want a suggestion, got %v", err)
	}
	_, _, err := db.Select(ctx, "products", Query{Filters: []Filter{{Column: "nme", Op: "eq", Value: "x"}}})
	if err == nil || !strings.Contains(err.Error(), `did you mean "name"?`) {
		t.Fatalf("want a column suggestion, got %v", err)
	}
	_, _, err = db.Select(ctx, "products", Query{Filters: []Filter{{Column: "name", Op: "equals", Value: "x"}}})
	if err == nil || !strings.Contains(err.Error(), "use eq, neq") {
		t.Fatalf("want the valid operators, got %v", err)
	}
}

func TestReferencesMustPointAtAKey(t *testing.T) {
	db, ctx := shopDB(t)
	cases := map[string]ColumnDef{
		"but table \"ghosts\" does not exist": {Name: "ghost_id", Type: KindInteger, References: &Reference{Table: "ghosts"}},
		"products.sku, which does not exist":  {Name: "sku", Type: KindText, References: &Reference{Table: "products", Column: "sku"}},
		"must be the primary key or unique":   {Name: "product_name", Type: KindText, References: &Reference{Table: "products", Column: "name"}},
	}
	for want, col := range cases {
		if _, err := db.AddColumn(ctx, "orders", col); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	if _, err := db.CreateTable(ctx, TableDef{Name: "categories", Columns: []ColumnDef{{Name: "parent_id", Type: KindInteger, References: &Reference{Table: "categories"}}}}); err != nil {
		t.Fatalf("a table may reference itself: %v", err)
	}
}
