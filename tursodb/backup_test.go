package tursodb

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	_ "modernc.org/sqlite"
)

func TestSnapshotsArePlainSQLiteFilesAndRestore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	m := NewManager(filepath.Join(dir, "projects"))
	defer m.Close()
	db, err := m.Create(ctx, "snapshot1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateTable(ctx, TableDef{Name: "posts", Columns: []ColumnDef{{Name: "title", Type: KindText, Hidden: true}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Run(ctx, "CREATE INDEX posts_title ON posts (title); CREATE VIEW titles AS SELECT title FROM posts", nil, "sql"); err != nil {
		t.Fatal(err)
	}

	// Writers keep going while snapshots are taken.
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			db.SQL.ExecContext(ctx, "INSERT INTO posts (title) VALUES (?)", fmt.Sprint("busy ", i))
		}
	}()
	for i := range 3 {
		if err := db.Snapshot(ctx, filepath.Join(dir, fmt.Sprintf("busy%d.db", i))); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	wg.Wait()

	if _, err := db.SQL.ExecContext(ctx, "INSERT INTO posts (title) VALUES ('just before')"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "snapshot.db")
	if err := db.Snapshot(ctx, path); err != nil {
		t.Fatal(err)
	}

	for _, f := range []string{path, filepath.Join(dir, "busy2.db")} {
		lite, err := sql.Open("sqlite", "file:"+f+"?mode=ro")
		if err != nil {
			t.Fatal(err)
		}
		var check, mode string
		var n int
		if err := lite.QueryRow("PRAGMA integrity_check").Scan(&check); err != nil || check != "ok" {
			t.Fatalf("%s: integrity %q %v", f, check, err)
		}
		lite.QueryRow("PRAGMA journal_mode").Scan(&mode)
		if err := lite.QueryRow("SELECT COUNT(*) FROM titles WHERE title = 'just before'").Scan(&n); err != nil || (f == path && n != 1) {
			t.Fatalf("%s: %d rows written just before, %v", f, n, err)
		}
		lite.Close()
		if mode != "delete" {
			t.Fatalf("%s opened in %q mode", f, mode)
		}
	}

	if _, err := db.Run(ctx, "DELETE FROM posts; ALTER TABLE posts ADD COLUMN extra TEXT", nil, "sql"); err != nil {
		t.Fatal(err)
	}
	changes, unsubscribe := m.Bus.Subscribe("snapshot1")
	defer unsubscribe()
	if err := m.Restore(ctx, "snapshot1", path, "dashboard"); err != nil {
		t.Fatal(err)
	}
	if c := <-changes; c.Type != "SCHEMA" {
		t.Fatalf("restore published %+v", c)
	}
	if _, err := db.SQL.ExecContext(ctx, "SELECT 1"); err == nil {
		t.Fatal("the replaced database should be closed")
	}

	db, err = m.Open(ctx, "snapshot1")
	if err != nil {
		t.Fatal(err)
	}
	posts, err := db.Table(ctx, "posts")
	if err != nil {
		t.Fatal(err)
	}
	if posts.Column("extra") != nil || !posts.Column("title").Hidden {
		t.Fatalf("restored schema: %+v", posts.Columns)
	}
	if _, err := db.Insert(ctx, "posts", []map[string]any{{"title": "after restore"}}, Actor{Role: "service"}); err != nil {
		t.Fatal(err)
	}
	var mode string
	if err := db.SQL.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil || mode != "mvcc" {
		t.Fatalf("restored database runs in %q mode: %v", mode, err)
	}
	if rows, _, err := db.Select(ctx, "posts", Query{Filters: []Filter{{Column: "title", Op: "eq", Value: "just before"}}}); err != nil || len(rows) != 1 {
		t.Fatalf("restored rows: %v %v", rows, err)
	}

	if err := m.Restore(ctx, "snapshot1", filepath.Join(dir, "missing.db"), "dashboard"); err == nil {
		t.Fatal("restoring a file that isn't a database should fail")
	}
}
