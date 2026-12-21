package tursodb

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestDataPlane(t *testing.T) {
	ctx := context.Background()
	m := NewManager(t.TempDir())
	defer m.Close()

	db, err := m.Create(ctx, "testproj1")
	if err != nil {
		t.Fatal(err)
	}

	changes, stop := m.Bus.Subscribe("testproj1")
	defer stop()

	posts, err := db.CreateTable(ctx, TableDef{Name: "posts", Timestamps: true, Columns: []ColumnDef{
		{Name: "title", Type: KindText, NotNull: true},
		{Name: "public", Type: KindBoolean, Default: ptr("false")},
		{Name: "meta", Type: KindJSON},
		{Name: "embedding", Type: KindVector, Dimensions: 3},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(posts.Columns) != 7 || posts.Column("embedding").Dimensions != 3 {
		t.Fatalf("unexpected columns: %+v", posts.Columns)
	}

	m.OnWrite(func(ctx context.Context, w *Write) error {
		if w.Op == "insert" && w.New["title"] == "blocked" {
			return &RejectedError{Message: "nope", Status: 422}
		}
		return nil
	})

	actor := Actor{Role: "service", Source: "test"}
	rows, err := db.Insert(ctx, "posts", []map[string]any{
		{"title": "hello", "public": true, "meta": map[string]any{"a": 1}, "embedding": []any{1.0, 0.0, 0.0}},
		{"title": "world", "embedding": []any{0.0, 1.0, 0.0}},
	}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if rows[0]["public"] != true || len(rows[0]["embedding"].([]float32)) != 3 {
		t.Fatalf("bad decode: %#v", rows[0])
	}

	if _, err := db.Insert(ctx, "posts", []map[string]any{{"title": "blocked"}}, actor); err == nil {
		t.Fatal("hook should reject")
	}

	near, _, err := db.Select(ctx, "posts", Query{Nearest: &Nearest{Column: "embedding", Vector: []float32{0.1, 0.9, 0}}, Limit: 1})
	if err != nil || len(near) != 1 || near[0]["title"] != "world" {
		t.Fatalf("nearest: %v %v", near, err)
	}

	got, total, err := db.Select(ctx, "posts", Query{Filters: []Filter{{Column: "public", Op: "is", Value: "true"}}, Count: true})
	if err != nil || total != 1 || got[0]["title"] != "hello" {
		t.Fatalf("select: %v %d %v", got, total, err)
	}

	upd, err := db.Update(ctx, "posts", []Filter{{Column: "title", Op: "eq", Value: "world"}}, map[string]any{"public": true}, actor)
	if err != nil || len(upd) != 1 || upd[0]["public"] != true {
		t.Fatalf("update: %v %v", upd, err)
	}

	if _, err := db.AlterColumn(ctx, "posts", "title", ColumnDef{Name: "headline", Type: KindText, NotNull: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddColumn(ctx, "posts", ColumnDef{Name: "slug", Type: KindText}); err != nil {
		t.Fatal(err)
	}
	del, err := db.Delete(ctx, "posts", []Filter{{Column: "headline", Op: "in", Value: "(hello)"}}, actor)
	if err != nil || len(del) != 1 {
		t.Fatalf("delete: %v %v", del, err)
	}

	res, err := db.Run(ctx, "INSERT INTO posts (headline) VALUES ('raw; with semicolon'); SELECT headline FROM posts ORDER BY id", nil, "sql")
	if err != nil || len(res) != 2 || len(res[1].Rows) != 2 {
		t.Fatalf("run: %+v %v", res, err)
	}

	seen := map[string]int{}
	timeout := time.After(time.Second)
	for len(seen) < 4 {
		select {
		case c := <-changes:
			seen[c.Type]++
		case <-timeout:
			t.Fatalf("missing changes: %v", seen)
		}
	}
}

func TestSplit(t *testing.T) {
	got := Split("select 1; -- a; comment\nselect 'a;b'; CREATE TRIGGER t AFTER INSERT ON x BEGIN SELECT 1; SELECT 2; END; ")
	if len(got) != 3 || !strings.HasSuffix(got[2], "END") {
		t.Fatalf("%q", got)
	}
}

func ptr(s string) *string { return &s }
