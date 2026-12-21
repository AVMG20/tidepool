package tursodb

import (
	"context"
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
