package tursodb

import (
	"strings"
	"testing"
)

func TestSQLThatLeavesATransactionOpenIsRolledBack(t *testing.T) {
	_, db, ctx := scopeDB(t)
	if _, err := db.CreateTable(ctx, TableDef{Name: "notes", Columns: []ColumnDef{{Name: "body", Type: KindText}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Run(ctx, "BEGIN; INSERT INTO notes (body) VALUES ('lost')", nil, "sql"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		if _, err := db.Insert(ctx, "notes", []map[string]any{{"body": "kept"}}, Actor{Role: "service"}); err != nil {
			t.Fatal(err)
		}
	}
	if rows, _, err := db.Select(ctx, "notes", Query{}); err != nil || len(rows) != 4 {
		t.Fatalf("want the 4 kept rows, got %v %v", rows, err)
	}
}

func TestNearestSkipsRowsWithoutAVector(t *testing.T) {
	_, db, ctx := scopeDB(t)
	if _, err := db.CreateTable(ctx, TableDef{Name: "docs", Columns: []ColumnDef{{Name: "title", Type: KindText}, {Name: "embedding", Type: KindVector, Dimensions: 2}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Insert(ctx, "docs", []map[string]any{{"title": "pending"}, {"title": "far", "embedding": []any{0.0, 1.0}}, {"title": "near", "embedding": []any{1.0, 0.0}}}, Actor{Role: "service"}); err != nil {
		t.Fatal(err)
	}
	rows, total, err := db.Select(ctx, "docs", Query{Nearest: &Nearest{Column: "embedding", Vector: []float32{1, 0}}, Filters: []Filter{{Column: "title", Op: "neq", Value: "other"}}, Count: true})
	if err != nil || total != 2 || len(rows) != 2 || rows[0]["title"] != "near" {
		t.Fatalf("want near and far, got %v (%d) %v", rows, total, err)
	}
}

func TestLikeTreatsOnlyPercentAndUnderscoreAsWildcards(t *testing.T) {
	_, db, ctx := scopeDB(t)
	if _, err := db.CreateTable(ctx, TableDef{Name: "words", Columns: []ColumnDef{{Name: "w", Type: KindText}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Insert(ctx, "words", []map[string]any{{"w": "a?c"}, {"w": "abc"}, {"w": "a[b]c"}}, Actor{Role: "service"}); err != nil {
		t.Fatal(err)
	}
	for pattern, want := range map[string]int{"a?c": 1, "a[b]c": 1, "a_c": 2, "a%c": 3, "A%C": 0} {
		if rows, _, err := db.Select(ctx, "words", Query{Filters: []Filter{{Column: "w", Op: "like", Value: pattern}}}); err != nil || len(rows) != want {
			t.Errorf("like %s: want %d rows, got %v %v", pattern, want, rows, err)
		}
	}
}

func TestRebuildKeepsTriggersAndRefusesToDropConstraints(t *testing.T) {
	_, db, ctx := scopeDB(t)
	if _, err := db.Run(ctx, `CREATE TABLE plain (id INTEGER PRIMARY KEY, a TEXT, b TEXT);
CREATE UNIQUE INDEX plain_ab ON plain (a, b);
CREATE TRIGGER stamp AFTER INSERT ON plain BEGIN UPDATE plain SET b = 'set' WHERE id = NEW.id; END;
CREATE TABLE checked (id INTEGER PRIMARY KEY, n INTEGER CHECK (n > 0));
CREATE TABLE paired (id INTEGER PRIMARY KEY, a TEXT, b TEXT, UNIQUE (a, b));`, nil, "sql"); err != nil {
		t.Fatal(err)
	}

	col := ColumnDef{Name: "code", Type: KindText, Unique: true}
	if _, err := db.AddColumn(ctx, "plain", col); err != nil {
		t.Fatal(err)
	}
	res, err := db.Run(ctx, "SELECT name FROM sqlite_schema WHERE name IN ('stamp', 'plain_ab')", nil, "sql")
	if err != nil || len(res[0].Rows) != 2 {
		t.Fatalf("the index and trigger should survive, got %v %v", res, err)
	}
	if _, err := db.DropColumn(ctx, "plain", "a"); err != nil {
		t.Fatalf("a column goes with its index: %v", err)
	}
	for table, want := range map[string]string{"checked": "CHECK", "paired": "UNIQUE (a, b)"} {
		if _, err := db.AddColumn(ctx, table, col); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want a refusal naming %s, got %v", table, want, err)
		}
	}
}

func TestClientsDontSeeRowCounts(t *testing.T) {
	if got := (Table{Name: "notes", RowCount: 7}).ForClients().RowCount; got != 0 {
		t.Fatalf("a client learns of %d rows", got)
	}
}
