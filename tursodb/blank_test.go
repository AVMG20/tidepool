package tursodb

import (
	"path/filepath"
	"testing"
)

func TestBlankCopiesTheSchemaWithoutRows(t *testing.T) {
	ctx := t.Context()
	source := NewManager(t.TempDir())
	defer source.Close()
	live, err := source.Open(ctx, "livedb")
	if err != nil {
		t.Fatal(err)
	}
	created := "created()"
	if _, err := live.CreateTable(ctx, TableDef{Name: "authors", Columns: []ColumnDef{{Name: "name", Type: KindText, Unique: true, Rules: []string{"required"}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := live.CreateTable(ctx, TableDef{Name: "posts", Columns: []ColumnDef{
		{Name: "author_id", Type: KindInteger, References: &Reference{Table: "authors", Column: "id"}},
		{Name: "views", Type: KindInteger, ReadOnly: true},
		{Name: "at", Type: KindDatetime, Default: &created},
	}}); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"CREATE INDEX posts_author ON posts (author_id)",
		"CREATE VIEW popular AS SELECT * FROM posts WHERE views > 10",
		"CREATE TRIGGER count_views AFTER INSERT ON posts BEGIN UPDATE posts SET views = 11 WHERE id = NEW.id; END",
		"INSERT INTO authors (name) VALUES ('Ada')",
	} {
		if _, err := live.Run(ctx, stmt, nil, "sql"); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}

	dir := t.TempDir()
	if err := live.Blank(ctx, filepath.Join(dir, "copydb.db")); err != nil {
		t.Fatal(err)
	}
	m := NewManager(dir)
	defer m.Close()
	blank, err := m.Open(ctx, "copydb")
	if err != nil {
		t.Fatal(err)
	}

	service, client := Actor{Role: "service"}, Actor{Role: "anon", Source: "rest"}
	if rows, _, err := blank.Select(ctx, "authors", Query{}); err != nil || len(rows) != 0 {
		t.Fatalf("want no rows, got %v (%v)", rows, err)
	}
	if _, err := blank.Insert(ctx, "authors", []map[string]any{{"name": ""}}, service); err == nil {
		t.Error("the column rules should be copied")
	}
	if _, err := blank.Insert(ctx, "posts", []map[string]any{{"author_id": 1}}, service); err == nil {
		t.Error("the foreign key should be copied")
	}
	if _, err := blank.Insert(ctx, "authors", []map[string]any{{"name": "Bob"}}, service); err != nil {
		t.Fatal(err)
	}
	if _, err := blank.Insert(ctx, "posts", []map[string]any{{"author_id": 1, "views": 1}}, client); err == nil {
		t.Error("the read-only column should be copied")
	}
	rows, err := blank.Insert(ctx, "posts", []map[string]any{{"author_id": 1}}, service)
	if err != nil || rows[0]["at"] == nil {
		t.Fatalf("want a post with a time, got %v (%v)", rows, err)
	}
	if popular, _, err := blank.Select(ctx, "popular", Query{}); err != nil || len(popular) != 1 {
		t.Errorf("the view and trigger should be copied, got %v (%v)", popular, err)
	}
	if indexes, err := blank.Run(ctx, "SELECT name FROM sqlite_schema WHERE name = 'posts_author'", nil, "sql"); err != nil || len(indexes[0].Rows) != 1 {
		t.Errorf("the index should be copied, got %v (%v)", indexes, err)
	}
}
