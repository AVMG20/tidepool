package tursodb

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
)

func TestAfterHooksWriteInTheSameTransaction(t *testing.T) {
	ctx := context.Background()
	m := NewManager(t.TempDir())
	defer m.Close()
	db, err := m.Create(ctx, "hookproj1")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"orders", "audit"} {
		if _, err := db.CreateTable(ctx, TableDef{Name: name, Columns: []ColumnDef{{Name: "note", Type: KindText}}}); err != nil {
			t.Fatal(err)
		}
	}
	changes, stop := m.Bus.Subscribe("hookproj1")
	defer stop()

	var phases []string
	m.OnWrite(func(ctx context.Context, w *Write) error {
		phases = append(phases, w.Phase+" "+w.Table.Name)
		if w.Phase != "after" || w.Table.Name != "orders" {
			return nil
		}
		if _, err := db.Insert(ctx, "audit", []map[string]any{{"note": "order " + strings.Repeat("!", int(w.New["id"].(int64)))}}, w.Actor); err != nil {
			return err
		}
		if w.New["note"] == "refuse" {
			return &RejectedError{Status: 422, Message: "refused after the fact"}
		}
		return nil
	})
	actor := Actor{Role: "service", Source: "test"}

	if _, err := db.Insert(ctx, "orders", []map[string]any{{"note": "ok"}}, actor); err != nil {
		t.Fatal(err)
	}
	if strings.Join(phases, ",") != "before orders,after orders,before audit,after audit" {
		t.Fatalf("unexpected hook order %v", phases)
	}
	audit, _, _ := db.Select(ctx, "audit", Query{})
	if len(audit) != 1 || audit[0]["note"] != "order !" {
		t.Fatalf("the after hook should write the audit row, got %v", audit)
	}
	if got := []string{(<-changes).Table, (<-changes).Table}; got[0] != "orders" || got[1] != "audit" {
		t.Fatalf("changes should publish after commit, outer write first, got %v", got)
	}

	_, err = db.Insert(ctx, "orders", []map[string]any{{"note": "refuse"}}, actor)
	if r, ok := IsRejected(err); !ok || r.Message != "refused after the fact" {
		t.Fatalf("want the after hook's rejection, got %v", err)
	}
	orders, _, _ := db.Select(ctx, "orders", Query{})
	audit, _, _ = db.Select(ctx, "audit", Query{})
	if len(orders) != 1 || len(audit) != 1 {
		t.Fatalf("a rejected write rolls back its nested writes: %d orders, %d audit rows", len(orders), len(audit))
	}
	select {
	case c := <-changes:
		t.Fatalf("a rolled back write publishes nothing, got %v", c)
	default:
	}
}

func TestHooksCannotNestWritesForever(t *testing.T) {
	ctx := context.Background()
	m := NewManager(t.TempDir())
	defer m.Close()
	db, err := m.Create(ctx, "hookproj2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateTable(ctx, TableDef{Name: "loops", Columns: []ColumnDef{{Name: "n", Type: KindInteger}}}); err != nil {
		t.Fatal(err)
	}
	m.OnWrite(func(ctx context.Context, w *Write) error {
		if w.Phase != "after" {
			return nil
		}
		_, err := db.Insert(ctx, "loops", []map[string]any{{"n": w.New["n"].(int64) + 1}}, w.Actor)
		return err
	})

	_, err = db.Insert(ctx, "loops", []map[string]any{{"n": 1}}, Actor{Role: "service"})
	var rejected *RejectedError
	if !errors.As(err, &rejected) || !strings.Contains(rejected.Message, "levels deep") {
		t.Fatalf("want the depth guard, got %v", err)
	}
	if rows, _, _ := db.Select(ctx, "loops", Query{}); len(rows) != 0 {
		t.Fatalf("nothing should be written, got %v", rows)
	}
}

func TestAfterCommitRunsOnlyOnceTheWriteCommits(t *testing.T) {
	ctx := context.Background()
	m := NewManager(t.TempDir())
	defer m.Close()
	db, err := m.Create(ctx, "hookproj3")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"orders", "audit"} {
		if _, err := db.CreateTable(ctx, TableDef{Name: name, Columns: []ColumnDef{{Name: "note", Type: KindText}}}); err != nil {
			t.Fatal(err)
		}
	}

	var ran []string
	m.OnWrite(func(ctx context.Context, w *Write) error {
		if w.Phase != "after" {
			return nil
		}
		note, _ := w.New["note"].(string)
		AfterCommit(ctx, func() { ran = append(ran, w.Table.Name+":"+note) })
		if len(ran) > 0 {
			t.Errorf("%s ran before the commit", ran)
		}
		if w.Table.Name == "orders" {
			if _, err := db.Insert(ctx, "audit", []map[string]any{{"note": note}}, w.Actor); err != nil {
				return err
			}
		}
		if note == "refuse" {
			return &RejectedError{Status: 422, Message: "refused"}
		}
		return nil
	})
	actor := Actor{Role: "service", Source: "test"}

	if _, err := db.Insert(ctx, "orders", []map[string]any{{"note": "ok"}}, actor); err != nil {
		t.Fatal(err)
	}
	if strings.Join(ran, ",") != "orders:ok,audit:ok" {
		t.Fatalf("callbacks of the write and its nested writes should run after commit, got %v", ran)
	}

	ran = nil
	if _, err := db.Insert(ctx, "orders", []map[string]any{{"note": "refuse"}}, actor); err == nil {
		t.Fatal("want the rejection")
	}
	err = db.DryRun(ctx, func(ctx context.Context, _ *sql.Tx) error {
		_, err := db.Insert(ctx, "orders", []map[string]any{{"note": "dry"}}, actor)
		return err
	})
	if err != nil || len(ran) != 0 {
		t.Fatalf("rolled back and dry writes must not run callbacks, got %v, %v", ran, err)
	}

	AfterCommit(ctx, func() { ran = append(ran, "now") })
	if len(ran) != 1 {
		t.Fatal("without a write, the callback runs right away")
	}
}

func TestAFailedNestedWriteDropsItsAfterCommitCallbacks(t *testing.T) {
	ctx := context.Background()
	m := NewManager(t.TempDir())
	defer m.Close()
	db, err := m.Create(ctx, "hookproj4")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"orders", "audit"} {
		if _, err := db.CreateTable(ctx, TableDef{Name: name, Columns: []ColumnDef{{Name: "note", Type: KindText}}}); err != nil {
			t.Fatal(err)
		}
	}

	var ran []string
	m.OnWrite(func(ctx context.Context, w *Write) error {
		if w.Phase != "before" {
			return nil
		}
		AfterCommit(ctx, func() { ran = append(ran, w.Table.Name) })
		if w.Table.Name == "audit" {
			return &RejectedError{Status: 422, Message: "refused"}
		}
		// The order goes through even though its audit row is refused.
		db.Insert(ctx, "audit", []map[string]any{{"note": "x"}}, w.Actor)
		return nil
	})

	if _, err := db.Insert(ctx, "orders", []map[string]any{{"note": "ok"}}, Actor{Role: "service", Source: "test"}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(ran, ",") != "orders" {
		t.Fatalf("only the committed write's callback should run, got %v", ran)
	}
}
