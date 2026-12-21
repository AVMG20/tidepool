package tursodb

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRulesAreCheckedWhenSaved(t *testing.T) {
	for _, bad := range [][]string{{"requird"}, {"max"}, {"max:x"}, {"between:1"}, {"regex:abc"}, {"regex:/(/"}, {"in:"}, {"exists:no table"}, {"required:1"}} {
		if err := CheckRules(bad); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "valid rules") {
			t.Errorf("%v: want an error listing the valid rules, got %v", bad, err)
		}
	}
	if err := CheckRules([]string{"required", "string", "max:255", "between:1,5", "regex:/^[a-z]+$/i", "in:a,b", "exists:users,id", "unique", "nullable"}); err != nil {
		t.Fatal(err)
	}
}

func TestRulesValidateEveryWrite(t *testing.T) {
	ctx := context.Background()
	m := NewManager(t.TempDir())
	defer m.Close()
	db, err := m.Create(ctx, "rules1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateTable(ctx, TableDef{Name: "users", Columns: []ColumnDef{{Name: "name", Type: KindText}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Insert(ctx, "users", []map[string]any{{"name": "Ada"}}, Actor{Role: "service"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateTable(ctx, TableDef{Name: "items", Columns: []ColumnDef{
		{Name: "title", Type: KindText, Rules: []string{"required", "string", "max:10"}},
		{Name: "price", Type: KindReal, Rules: []string{"nullable", "numeric", "min:0"}},
		{Name: "qty", Type: KindInteger, Rules: []string{"integer", "between:1,5"}},
		{Name: "email", Type: KindText, Rules: []string{"email"}},
		{Name: "site", Type: KindText, Rules: []string{"url"}},
		{Name: "code", Type: KindText, Rules: []string{"regex:/^[a-z]+$/i", "size:3"}},
		{Name: "status", Type: KindText, Rules: []string{"in:draft,published"}},
		{Name: "slug", Type: KindText, Rules: []string{"alpha_dash", "lowercase", "unique"}},
		{Name: "owner_id", Type: KindInteger, Rules: []string{"exists:users,id"}},
		{Name: "tags", Type: KindJSON, Rules: []string{"array", "max:2"}},
		{Name: "starts", Type: KindText, Rules: []string{"date"}},
		{Name: "ref", Type: KindText, Rules: []string{"uuid"}},
		{Name: "prefix", Type: KindText, Rules: []string{"starts_with:tp_,sk_"}},
	}}); err != nil {
		t.Fatal(err)
	}
	actor := Actor{Role: "service"}

	valid := map[string]any{"title": "Lamp", "price": 9.5, "qty": float64(2), "email": "a@b.co", "site": "https://x.io", "code": "AbC", "status": "draft",
		"slug": "my-lamp", "owner_id": float64(1), "tags": []any{"a"}, "starts": "2026-01-02", "ref": "6f1c7a8e-3b7d-4d7c-9a51-2d9f1f0b7a11", "prefix": "tp_x"}
	if _, err := db.Insert(ctx, "items", []map[string]any{valid}, actor); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		field string
		value any
		want  string
	}{
		{"title", nil, "The title field is required."},
		{"title", "", "The title field is required."},
		{"title", "far too long title", "The title field must not be greater than 10 characters."},
		{"title", float64(3), "The title field must be a string."},
		{"price", float64(-1), "The price field must be at least 0."},
		{"price", "cheap", "The price field must be a number."},
		{"qty", 2.5, "The qty field must be an integer."},
		{"qty", float64(9), "The qty field must be between 1 and 5."},
		{"email", "nope", "The email field must be a valid email address."},
		{"site", "x.io", "The site field must be a valid URL."},
		{"code", "ab1", "The code field format is invalid."},
		{"code", "abcd", "The code field must be 3 characters."},
		{"status", "gone", "The selected status is invalid."},
		{"slug", "My Lamp", "The slug field must only contain letters, numbers, dashes, and underscores."},
		{"slug", "my-lamp", "The slug has already been taken."},
		{"owner_id", float64(42), "The selected owner id is invalid."},
		{"tags", []any{"a", "b", "c"}, "The tags field must not be greater than 2 items."},
		{"tags", "x", "The tags field must be an array."},
		{"starts", "soon", "The starts field must be a valid date."},
		{"ref", "123", "The ref field must be a valid UUID."},
		{"prefix", "pk_1", "The prefix field must start with one of the following: tp_, sk_."},
	}
	for _, c := range cases {
		rec := map[string]any{"title": "Ok"}
		rec[c.field] = c.value
		if c.field == "slug" && c.value == "my-lamp" {
			rec["slug"] = "my-lamp"
		}
		_, err := db.Insert(ctx, "items", []map[string]any{rec}, actor)
		var invalid *ValidationError
		if !errors.As(err, &invalid) || !strings.Contains(strings.Join(invalid.Fields[c.field], " "), c.want) {
			t.Errorf("%s=%v: want %q, got %v", c.field, c.value, c.want, err)
		}
	}

	if _, err := db.Insert(ctx, "items", []map[string]any{{"title": "Ok", "price": nil}}, actor); err != nil {
		t.Errorf("nullable should allow null: %v", err)
	}

	_, err = db.Insert(ctx, "items", []map[string]any{{"title": "A"}, {"price": float64(-2)}}, actor)
	var invalid *ValidationError
	if !errors.As(err, &invalid) || invalid.Row != 1 || len(invalid.Fields) != 2 || err.Error() != "The title field is required. (and 1 more error)" {
		t.Fatalf("bulk insert: want row 1 with two errors, got %#v (%v)", invalid, err)
	}

	if _, err := db.Update(ctx, "items", []Filter{{Column: "id", Op: "eq", Value: 1}}, map[string]any{"slug": "my-lamp", "price": float64(1)}, actor); err != nil {
		t.Fatalf("unique must skip the row being updated: %v", err)
	}
	if _, err := db.Update(ctx, "items", []Filter{{Column: "id", Op: "eq", Value: 2}}, map[string]any{"slug": "my-lamp"}, actor); err == nil {
		t.Fatal("unique must catch another row's value on update")
	}
	if _, err := db.Update(ctx, "items", []Filter{{Column: "id", Op: "eq", Value: 1}}, map[string]any{"title": ""}, actor); err == nil {
		t.Fatal("required applies to fields in the update")
	}
}

func TestRulesRunAfterBeforeHooks(t *testing.T) {
	ctx := context.Background()
	m := NewManager(t.TempDir())
	defer m.Close()
	db, err := m.Create(ctx, "rules2")
	if err != nil {
		t.Fatal(err)
	}
	m.OnWrite(func(ctx context.Context, w *Write) error {
		if w.Table.Name == "posts" && w.Op == "insert" {
			w.New["slug"] = "from-hook"
		}
		return nil
	})
	if _, err := db.CreateTable(ctx, TableDef{Name: "posts", Columns: []ColumnDef{
		{Name: "title", Type: KindText},
		{Name: "slug", Type: KindText, ReadOnly: true, Rules: []string{"required", "alpha_dash"}},
	}}); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Insert(ctx, "posts", []map[string]any{{"title": "Hi"}}, Actor{Role: "authenticated"})
	if err != nil || rows[0]["slug"] != "from-hook" {
		t.Fatalf("a hook should fill a required read-only field: %v %v", rows, err)
	}
	if _, err := db.SetColumnRules(ctx, "posts", "title", []string{"bogus"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("want ErrInvalid for an unknown rule, got %v", err)
	}
	tbl, err := db.SetColumnRules(ctx, "posts", "title", []string{"required", "max:3"})
	if err != nil || strings.Join(tbl.Column("title").Rules, "|") != "required|max:3" || !tbl.Column("slug").ReadOnly {
		t.Fatalf("rules were not saved alongside the flags: %v %+v", err, tbl)
	}
	if _, err := db.Insert(ctx, "posts", []map[string]any{{"title": "Too long"}}, Actor{Role: "service"}); err == nil {
		t.Fatal("rules apply to the service role too")
	}
}
