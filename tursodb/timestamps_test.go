package tursodb

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestTimestampsAreSetAndRefreshed(t *testing.T) {
	ctx := context.Background()
	m := NewManager(t.TempDir())
	defer m.Close()
	db, err := m.Create(ctx, "stamps1")
	if err != nil {
		t.Fatal(err)
	}
	posts, err := db.CreateTable(ctx, TableDef{Name: "posts", Timestamps: true, Columns: []ColumnDef{{Name: "title", Type: KindText}}})
	if err != nil {
		t.Fatal(err)
	}
	created, updated := posts.Column("created_at"), posts.Column("updated_at")
	if created == nil || updated == nil || created.Auto != AutoCreated || updated.Auto != AutoUpdated || !updated.ReadOnly || !updated.NotNull {
		t.Fatalf("timestamps should add created_at and updated_at: %+v", posts.Columns)
	}
	if _, err := db.CreateTable(ctx, TableDef{Name: "comments", Columns: []ColumnDef{{Name: "post_id", Type: KindInteger}}}); err != nil {
		t.Fatal(err)
	}

	service := Actor{Role: "service"}
	rows, err := db.Insert(ctx, "posts", []map[string]any{{"title": "Hello"}}, service)
	if err != nil {
		t.Fatal(err)
	}
	first := rows[0]
	if first["created_at"] == nil || first["created_at"] != first["updated_at"] {
		t.Fatalf("both timestamps should be set on insert: %v", first)
	}

	time.Sleep(5 * time.Millisecond)
	rows, err = db.Update(ctx, "posts", []Filter{{Column: "id", Op: "eq", Value: 1}}, map[string]any{"title": "Edited"}, service)
	if err != nil {
		t.Fatal(err)
	}
	// Compared as times: Turso drops trailing zeros of the milliseconds
	// ("…59.18Z"), so the strings don't always sort.
	before, _ := time.Parse(time.RFC3339Nano, first["updated_at"].(string))
	after, _ := time.Parse(time.RFC3339Nano, rows[0]["updated_at"].(string))
	if rows[0]["created_at"] != first["created_at"] || !after.After(before) {
		t.Fatalf("an update should bump updated_at only: before %v, after %v", first, rows[0])
	}

	client := Actor{Role: "authenticated"}
	var readOnly *ReadOnlyError
	if _, err := db.Update(ctx, "posts", []Filter{{Column: "id", Op: "eq", Value: 1}}, map[string]any{"updated_at": "2000-01-01T00:00:00Z"}, client); !errors.As(err, &readOnly) {
		t.Fatalf("a client must not set updated_at, got %v", err)
	}
	rows, err = db.Update(ctx, "posts", []Filter{{Column: "id", Op: "eq", Value: 1}}, map[string]any{"updated_at": "2000-01-01T00:00:00Z"}, service)
	if err != nil || rows[0]["updated_at"] != "2000-01-01T00:00:00.000Z" {
		t.Fatalf("the service role may set updated_at explicitly: %v %v", rows, err)
	}

	def := updated.Def()
	def.Name = "modified"
	if _, err := db.AlterColumn(ctx, "posts", "updated_at", def); err != nil {
		t.Fatal(err)
	}
	posts, err = db.RenameColumn(ctx, "posts", "modified", "edited_at")
	if err != nil || posts.Column("edited_at").Auto != AutoUpdated || !posts.Column("edited_at").ReadOnly {
		t.Fatalf("a renamed updated() column should keep refreshing: %v %+v", err, posts)
	}

	m.OnWrite(func(ctx context.Context, w *Write) error {
		if w.Table.Name == "comments" && w.Phase == "after" && w.Op == "insert" {
			_, err := db.Update(ctx, "posts", []Filter{{Column: "id", Op: "eq", Value: w.New["post_id"]}}, map[string]any{}, w.Actor)
			return err
		}
		return nil
	})
	if _, err := db.Insert(ctx, "comments", []map[string]any{{"post_id": 1}}, client); err != nil {
		t.Fatal(err)
	}
	got, _, err := db.Select(ctx, "posts", Query{})
	if err != nil || got[0]["edited_at"] == "2000-01-01T00:00:00Z" {
		t.Fatalf("a hook's nested update should bump the timestamp: %v %v", got, err)
	}

	stamps, err := db.AddColumn(ctx, "posts", ColumnDef{Name: "published_at", Type: KindDatetime, Default: ptr("created()")})
	if err != nil || stamps.Column("published_at").Auto != AutoCreated {
		t.Fatalf("an existing table should take a created() column: %v", err)
	}
	if rows, _, _ := db.Select(ctx, "posts", Query{}); rows[0]["published_at"] == nil {
		t.Fatal("existing rows should get the time the column was added")
	}
	if _, err := db.AddColumn(ctx, "posts", ColumnDef{Name: "n", Type: KindInteger, Default: ptr("updated()")}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("updated() needs a datetime column, got %v", err)
	}
	posts, err = db.SetColumnAccess(ctx, "posts", "edited_at", nil, new(bool))
	if err != nil {
		t.Fatal(err)
	}
	if posts, _ = db.AlterColumn(ctx, "posts", "edited_at", posts.Column("edited_at").Def()); posts.Column("edited_at").ReadOnly {
		t.Fatal("turning read_only off on an automatic column should stick")
	}
}

func TestUUIDPrimaryKey(t *testing.T) {
	ctx := context.Background()
	m := NewManager(t.TempDir())
	defer m.Close()
	db, err := m.Create(ctx, "uuidpk1")
	if err != nil {
		t.Fatal(err)
	}

	tbl, err := db.CreateTable(ctx, TableDef{Name: "notes", IDType: "uuid", Columns: []ColumnDef{{Name: "body", Type: KindText}}})
	if err != nil {
		t.Fatal(err)
	}
	if id := tbl.Column("id"); id == nil || !id.PrimaryKey || id.Kind != KindUUID || !id.NotNull {
		t.Fatalf("id column: %+v", id)
	}
	if _, err := db.CreateTable(ctx, TableDef{Name: "comments", Columns: []ColumnDef{
		{Name: "note_id", Type: KindUUID, References: &Reference{Table: "notes", OnDelete: "cascade"}},
	}}); err != nil {
		t.Fatal(err)
	}

	actor := Actor{Role: "service", Source: "test"}
	rows, err := db.Insert(ctx, "notes", []map[string]any{{"body": "a"}, {"body": "b"}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	a, b := rows[0]["id"].(string), rows[1]["id"].(string)
	if len(a) != 36 || a[14] != '7' || a == b {
		t.Fatalf("ids %q %q", a, b)
	}
	if _, err := db.Insert(ctx, "comments", []map[string]any{{"note_id": a}}, actor); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Insert(ctx, "comments", []map[string]any{{"note_id": "00000000-0000-7000-8000-000000000000"}}, actor); err == nil {
		t.Fatal("foreign key to a missing note should fail")
	}
	upd, err := db.Update(ctx, "notes", []Filter{{Column: "id", Op: "eq", Value: a}}, map[string]any{"body": "A"}, actor)
	if err != nil || len(upd) != 1 {
		t.Fatalf("update by uuid: %v %v", upd, err)
	}
	if _, err := db.Delete(ctx, "notes", []Filter{{Column: "id", Op: "eq", Value: a}}, actor); err != nil {
		t.Fatal(err)
	}
	left, _, _ := db.Select(ctx, "comments", Query{})
	if len(left) != 0 {
		t.Fatalf("cascade left %v", left)
	}

	if _, err := db.CreateTable(ctx, TableDef{Name: "bad", IDType: "bigint"}); err == nil {
		t.Fatal("unknown id_type should fail")
	}
}

func TestFormatTimeKeepsMilliseconds(t *testing.T) {
	at := time.Date(2026, 12, 21, 13, 21, 37, 870_000_000, time.UTC)
	if got := formatTime(at); got != "2026-12-21T13:21:37.870Z" {
		t.Fatalf("got %s", got)
	}
	if got := formatTime(at.Add(1500)); got != "2026-12-21T13:21:37.8700015Z" {
		t.Fatalf("finer precision: got %s", got)
	}
}
