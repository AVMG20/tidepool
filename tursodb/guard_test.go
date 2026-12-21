package tursodb

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRawSQLCannotReachOtherFiles(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	m := NewManager(dir)
	defer m.Close()
	db, err := m.Create(ctx, "guard1")
	if err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(dir, "copy.db")
	for _, q := range []string{
		"VACUUM INTO '" + out + "'",
		"/* hi */ vacuum main into '" + out + "'",
		"select 1; VACUUM INTO '" + out + "'",
		"ATTACH DATABASE '" + filepath.Join(dir, "other.db") + "' AS o",
		"explain detach o",
	} {
		if _, err := db.Run(ctx, q, nil, "sql"); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: want ErrInvalid, got %v", q, err)
		}
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("VACUUM INTO wrote a file")
	}

	for _, q := range []string{"SELECT 'vacuum into x', \"attach\" FROM (SELECT 1 AS \"attach\")", "-- attach\nSELECT 1"} {
		if _, err := db.Run(ctx, q, nil, "sql"); err != nil {
			t.Errorf("%s: %v", q, err)
		}
	}
}

func TestColumnDefaultsCannotInjectSQL(t *testing.T) {
	ctx := context.Background()
	m := NewManager(t.TempDir())
	defer m.Close()
	db, err := m.Create(ctx, "guard2")
	if err != nil {
		t.Fatal(err)
	}

	for i, d := range []string{"(1)); CREATE TABLE evil(z); --)", "(1) || (2)", "(1 /* x */)"} {
		def := d
		if _, err := db.CreateTable(ctx, TableDef{Name: "t" + string(rune('a'+i)), Columns: []ColumnDef{{Name: "c", Type: KindText, Default: &def}}}); !errors.Is(err, ErrInvalid) {
			t.Errorf("default %s: want ErrInvalid, got %v", d, err)
		}
	}
	quoted := "'x') ; CREATE TABLE evil(z); --'"
	tbl, err := db.CreateTable(ctx, TableDef{Name: "ok", Columns: []ColumnDef{{Name: "c", Type: KindText, Default: &quoted}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Table(ctx, "evil"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a default created a table: %s", tbl.SQL)
	}
	rows, err := db.Insert(ctx, "ok", []map[string]any{{}}, Actor{Role: "service"})
	if err != nil || rows[0]["c"] != quoted {
		t.Fatalf("the default should be stored as a literal, got %v %v", rows, err)
	}
}

func TestAlterColumnKeepsRowsIndexesAndForeignKeys(t *testing.T) {
	ctx := context.Background()
	m := NewManager(t.TempDir())
	defer m.Close()
	db, err := m.Create(ctx, "alter1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateTable(ctx, TableDef{Name: "authors", Columns: []ColumnDef{{Name: "name", Type: KindText}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateTable(ctx, TableDef{Name: "posts", Columns: []ColumnDef{
		{Name: "title", Type: KindText},
		{Name: "author_id", Type: KindInteger, References: &Reference{Table: "authors", Column: "id", OnDelete: "cascade"}},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateIndex(ctx, "posts", "", []string{"title"}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Run(ctx, "INSERT INTO authors (name) VALUES ('Ada'); INSERT INTO posts (title, author_id) VALUES ('Hello', 1)", nil, "sql"); err != nil {
		t.Fatal(err)
	}

	posts, err := db.AlterColumn(ctx, "posts", "title", ColumnDef{Name: "headline", Type: KindText, NotNull: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(posts.Indexes) != 1 || posts.Indexes[0].Columns[0] != "headline" {
		t.Fatalf("the index on the renamed column was lost: %+v", posts.Indexes)
	}
	if ref := posts.Column("author_id").References; ref == nil || ref.Table != "authors" {
		t.Fatalf("the foreign key was lost: %+v", posts.Column("author_id"))
	}
	if _, err := db.AlterColumn(ctx, "authors", "name", ColumnDef{Name: "full_name", Type: KindText}); err != nil {
		t.Fatal(err)
	}
	rows, _, err := db.Select(ctx, "posts", Query{})
	if err != nil || len(rows) != 1 || rows[0]["headline"] != "Hello" || rows[0]["author_id"] != int64(1) {
		t.Fatalf("rows were not kept: %v %v", rows, err)
	}
	if _, err := db.AlterColumn(ctx, "posts", "missing", ColumnDef{Name: "x", Type: KindText}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestInternalIndexesCannotBeDropped(t *testing.T) {
	ctx := context.Background()
	m := NewManager(t.TempDir())
	defer m.Close()
	db, err := m.Create(ctx, "index1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Run(ctx, "CREATE TABLE _tp_secret (x TEXT); CREATE INDEX secret_x ON _tp_secret (x)", nil, "sql"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"secret_x", "missing"} {
		if err := db.DropIndex(ctx, name); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: want ErrNotFound, got %v", name, err)
		}
	}
}

func TestBooleansRoundTrip(t *testing.T) {
	ctx := context.Background()
	m := NewManager(t.TempDir())
	defer m.Close()
	db, err := m.Create(ctx, "bools1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateTable(ctx, TableDef{Name: "flags", Columns: []ColumnDef{{Name: "on", Type: KindBoolean}}}); err != nil {
		t.Fatal(err)
	}
	actor := Actor{Role: "service"}
	rows, err := db.Insert(ctx, "flags", []map[string]any{{"on": true}, {"on": "false"}, {"on": 1}, {"on": float64(0)}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{true, false, true, false} {
		if rows[i]["on"] != want {
			t.Errorf("row %d: want %v, got %v", i, want, rows[i]["on"])
		}
	}
	if _, err := db.Insert(ctx, "flags", []map[string]any{{"on": "maybe"}}, actor); !errors.Is(err, ErrInvalid) {
		t.Fatalf("want ErrInvalid for a non-boolean, got %v", err)
	}
}

func TestColumnAccessFollowsRenamesAndDrops(t *testing.T) {
	ctx := context.Background()
	m := NewManager(t.TempDir())
	defer m.Close()
	db, err := m.Create(ctx, "access1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateTable(ctx, TableDef{Name: "a", Columns: []ColumnDef{{Name: "x", Type: KindText, Hidden: true}, {Name: "y", Type: KindText, ReadOnly: true}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DropColumn(ctx, "a", "y"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddColumn(ctx, "a", ColumnDef{Name: "y", Type: KindText}); err != nil {
		t.Fatal(err)
	}
	if err := db.RenameTable(ctx, "a", "b"); err != nil {
		t.Fatal(err)
	}
	b, err := db.Table(ctx, "b")
	if err != nil {
		t.Fatal(err)
	}
	if !b.Column("x").Hidden || b.Column("y").ReadOnly {
		t.Fatalf("flags did not follow the table: %+v", b.Columns)
	}
	if err := db.DropTable(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	b, err = db.CreateTable(ctx, TableDef{Name: "b", Columns: []ColumnDef{{Name: "x", Type: KindText}}})
	if err != nil || b.Column("x").Hidden {
		t.Fatalf("a dropped table's flags came back: %v %+v", err, b)
	}
	if _, err := db.Table(ctx, metaTable); !errors.Is(err, ErrNotFound) {
		t.Fatal("the meta table must be internal")
	}
}
