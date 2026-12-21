package tursodb

import (
	"context"
	"errors"
	"testing"
)

func scopeDB(t *testing.T) (*Manager, *DB, context.Context) {
	t.Helper()
	ctx := context.Background()
	m := NewManager(t.TempDir())
	t.Cleanup(m.Close)
	db, err := m.Create(ctx, "scopeproj1")
	if err != nil {
		t.Fatal(err)
	}
	return m, db, ctx
}

func TestOwnerColumnScopesClients(t *testing.T) {
	_, db, ctx := scopeDB(t)
	if _, err := db.CreateTable(ctx, TableDef{Name: "todos", Columns: []ColumnDef{
		{Name: "title", Type: KindText},
		{Name: "user_id", Type: KindUUID, Owner: true},
	}}); err != nil {
		t.Fatal(err)
	}
	ada := Actor{Role: "authenticated", UserID: "ada", Source: "rest"}
	bob := Actor{Role: "authenticated", UserID: "bob", Source: "rest"}
	anon := Actor{Role: "anon", Source: "rest"}
	service := Actor{Role: "service", Source: "rest"}

	rows, err := db.Insert(ctx, "todos", []map[string]any{{"title": "ada 1"}, {"title": "ada 2"}}, ada)
	if err != nil || rows[0]["user_id"] != "ada" {
		t.Fatalf("an end user's insert should own the row: %v %v", rows, err)
	}
	if _, err := db.Insert(ctx, "todos", []map[string]any{{"title": "bob 1"}}, bob); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Insert(ctx, "todos", []map[string]any{{"title": "stolen", "user_id": "ada"}}, bob); !errors.As(err, new(*ReadOnlyError)) {
		t.Fatalf("a client can't set the owner column, got %v", err)
	}
	if _, err := db.Insert(ctx, "todos", []map[string]any{{"title": "anon"}}, anon); err == nil {
		t.Fatal("the anon key can't insert into a table with an owner column")
	} else if r, ok := IsRejected(err); !ok || r.Status != 401 {
		t.Fatalf("want a 401, got %v", err)
	}
	if rows, err := db.Insert(ctx, "todos", []map[string]any{{"title": "by the server", "user_id": "carol"}}, service); err != nil || rows[0]["user_id"] != "carol" {
		t.Fatalf("the service role sets the owner itself: %v %v", rows, err)
	}

	count := func(actor Actor, filters ...Filter) (int, int64) {
		t.Helper()
		rows, total, err := db.Select(ctx, "todos", Query{Actor: actor, Filters: filters, Count: true})
		if err != nil {
			t.Fatal(err)
		}
		return len(rows), total
	}
	if n, total := count(ada); n != 2 || total != 2 {
		t.Fatalf("ada should read her 2 todos, got %d (total %d)", n, total)
	}
	if n, _ := count(bob, Filter{Column: "title", Op: "like", Value: "ada*"}); n != 0 {
		t.Fatalf("bob's filters can't widen his scope, got %d", n)
	}
	if n, _ := count(anon); n != 0 {
		t.Fatalf("the anon key reads nothing, got %d", n)
	}
	if n, _ := count(service); n != 4 {
		t.Fatalf("the service role reads everything, got %d", n)
	}

	if _, err := db.Update(ctx, "todos", []Filter{{Column: "title", Op: "eq", Value: "ada 1"}}, map[string]any{"user_id": "bob"}, ada); !errors.As(err, new(*ReadOnlyError)) {
		t.Fatalf("a client can't give a row away, got %v", err)
	}
	if rows, err := db.Update(ctx, "todos", []Filter{{Column: "title", Op: "eq", Value: "ada 1"}}, map[string]any{"title": "hacked"}, bob); err != nil || len(rows) != 0 {
		t.Fatalf("bob can't update ada's todo: %v %v", rows, err)
	}
	if rows, err := db.Delete(ctx, "todos", []Filter{{Column: "id", Op: "gt", Value: 0}}, bob); err != nil || len(rows) != 1 || rows[0]["title"] != "bob 1" {
		t.Fatalf("bob's delete only reaches his own row: %v %v", rows, err)
	}
	if _, err := db.Delete(ctx, "todos", []Filter{{Column: "id", Op: "gt", Value: 0}}, anon); err == nil {
		t.Fatal("the anon key can't delete from a table with an owner column")
	}
	if n, _ := count(ada); n != 2 {
		t.Fatalf("ada's todos should be untouched, got %d", n)
	}
}

func TestOwnerColumnIsCheckedWhenSaved(t *testing.T) {
	_, db, ctx := scopeDB(t)
	if _, err := db.CreateTable(ctx, TableDef{Name: "notes", Columns: []ColumnDef{{Name: "owner_id", Type: KindInteger, Owner: true}}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an integer owner column should be refused, got %v", err)
	}
	if _, err := db.CreateTable(ctx, TableDef{Name: "notes", Columns: []ColumnDef{{Name: "a", Type: KindText}, {Name: "b", Type: KindText}}}); err != nil {
		t.Fatal(err)
	}
	table, err := db.SetColumnOwner(ctx, "notes", "a", true)
	if err != nil || table.Owner() == nil || table.Owner().Name != "a" {
		t.Fatalf("a should be the owner: %v", err)
	}
	if _, err := db.SetColumnOwner(ctx, "notes", "b", true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a second owner column should be refused, got %v", err)
	}
	table, err = db.RenameColumn(ctx, "notes", "a", "author")
	if err != nil || table.Owner() == nil || table.Owner().Name != "author" {
		t.Fatalf("the owner flag should follow a rename: %v", err)
	}
	def := table.Column("author").Def()
	def.NotNull = false
	if table, err = db.AlterColumn(ctx, "notes", "author", def); err != nil || table.Owner() == nil {
		t.Fatalf("the owner flag should survive a rebuild: %v", err)
	}
}

func TestReadHooksScopeClientReads(t *testing.T) {
	m, db, ctx := scopeDB(t)
	if _, err := db.CreateTable(ctx, TableDef{Name: "posts", Columns: []ColumnDef{
		{Name: "title", Type: KindText},
		{Name: "public", Type: KindBoolean},
		{Name: "author", Type: KindText, Hidden: true},
	}}); err != nil {
		t.Fatal(err)
	}
	service := Actor{Role: "service", Source: "test"}
	if _, err := db.Insert(ctx, "posts", []map[string]any{
		{"title": "ada public", "public": true, "author": "ada"},
		{"title": "ada draft", "public": false, "author": "ada"},
		{"title": "bob draft", "public": false, "author": "bob"},
	}, service); err != nil {
		t.Fatal(err)
	}

	m.OnRead(func(ctx context.Context, r *Read) error {
		if r.Actor.Role == "anon" && r.Actor.Claims["blocked"] == true {
			return &RejectedError{Status: 403, Message: "blocked"}
		}
		r.Scope = append(r.Scope, []Filter{{Column: "public", Op: "eq", Value: true}, {Column: "author", Op: "eq", Value: r.Actor.UserID}})
		return nil
	})

	titles := func(actor Actor) []any {
		t.Helper()
		rows, _, err := db.Select(ctx, "posts", Query{Actor: actor, Order: []Order{{Column: "id"}}})
		if err != nil {
			t.Fatal(err)
		}
		var out []any
		for _, r := range rows {
			out = append(out, r["title"])
		}
		return out
	}
	if got := titles(Actor{Role: "authenticated", UserID: "bob"}); len(got) != 2 || got[0] != "ada public" || got[1] != "bob draft" {
		t.Fatalf("bob sees public posts and his own, got %v", got)
	}
	if got := titles(Actor{Role: "anon"}); len(got) != 1 {
		t.Fatalf("the anon key sees public posts, got %v", got)
	}
	if got := titles(service); len(got) != 3 {
		t.Fatalf("the service role sees everything, got %v", got)
	}
	if _, _, err := db.Select(ctx, "posts", Query{Actor: Actor{Role: "anon", Claims: map[string]any{"blocked": true}}}); err == nil {
		t.Fatal("a rejecting read hook denies the read")
	}

	scope, err := db.ReadScope(ctx, mustTable(t, db, "posts"), Actor{Role: "authenticated", UserID: "bob"})
	if err != nil {
		t.Fatal(err)
	}
	insert := Change{Type: "INSERT", Record: map[string]any{"public": false, "author": "ada"}}
	if _, ok := scope.Visible(insert); ok {
		t.Fatal("bob must not see ada's new draft")
	}
	leave := Change{Type: "UPDATE", Record: map[string]any{"public": false, "author": "ada"}, OldRecord: map[string]any{"public": true, "author": "ada"}}
	if c, ok := scope.Visible(leave); !ok || c.Record != nil || c.OldRecord == nil {
		t.Fatalf("a post leaving bob's scope arrives without its new values, got %v %v", c, ok)
	}
	enter := Change{Type: "UPDATE", Record: map[string]any{"public": int64(1), "author": "ada"}, OldRecord: map[string]any{"public": int64(0), "author": "ada"}}
	if c, ok := scope.Visible(enter); !ok || c.Record == nil || c.OldRecord != nil {
		t.Fatalf("a post entering bob's scope arrives without its old values, got %v %v", c, ok)
	}
	if c, ok := scope.Visible(Change{Type: "DELETE", Count: 3}); !ok || c.Count != 3 {
		t.Fatal("raw SQL changes without records pass")
	}
}

func TestScopeFiltersMatchInMemoryLikeSQL(t *testing.T) {
	rec := map[string]any{"n": int64(5), "s": "b", "flag": true, "none": nil}
	cases := []struct {
		f    Filter
		want bool
	}{
		{Filter{Column: "n", Op: "eq", Value: 5}, true},
		{Filter{Column: "n", Op: "eq", Value: "5"}, true},
		{Filter{Column: "n", Op: "gt", Value: 4.5}, true},
		{Filter{Column: "n", Op: "lte", Value: float64(4)}, false},
		{Filter{Column: "s", Op: "lt", Value: "c"}, true},
		{Filter{Column: "s", Op: "neq", Value: "b"}, false},
		{Filter{Column: "s", Op: "in", Value: []any{"a", "b"}}, true},
		{Filter{Column: "s", Op: "in", Value: []any{}}, false},
		{Filter{Column: "flag", Op: "eq", Value: true}, true},
		{Filter{Column: "flag", Op: "is", Value: "true"}, true},
		{Filter{Column: "none", Op: "is", Value: nil}, true},
		{Filter{Column: "none", Op: "eq", Value: "x"}, false},
		{Filter{Column: "none", Op: "neq", Value: "x"}, false},
		{Filter{Column: "missing", Op: "eq", Value: 1}, false},
	}
	for _, c := range cases {
		if got := c.f.Match(rec); got != c.want {
			t.Errorf("%v: got %v, want %v", c.f, got, c.want)
		}
	}
}

func mustTable(t *testing.T, db *DB, name string) *Table {
	t.Helper()
	table, err := db.Table(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	return table
}
