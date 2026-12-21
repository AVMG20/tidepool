package tursodb

import (
	"context"
	"slices"
	"testing"
)

func TestParseRename(t *testing.T) {
	cases := map[string]rename{
		`ALTER TABLE posts RENAME TO articles`:                     {table: "posts", to: "articles"},
		`alter table "my posts" rename to [Articles];`:             {table: "my posts", to: "Articles"},
		"ALTER TABLE main.`posts` RENAME COLUMN title TO headline": {table: "posts", column: "title", to: "headline"},
		`ALTER TABLE posts /* c */ RENAME "ti""tle" TO 'headline'`: {table: "posts", column: `ti"tle`, to: "headline"},
		"ALTER TABLE posts -- why\n RENAME COLUMN a TO b":          {table: "posts", column: "a", to: "b"},
	}
	for stmt, want := range cases {
		got, ok := parseRename(stmt)
		if !ok || got != want {
			t.Errorf("parseRename(%q) = %+v, %v; want %+v", stmt, got, ok, want)
		}
	}
	for _, stmt := range []string{
		`ALTER TABLE posts ADD COLUMN rename TEXT`,
		`ALTER TABLE posts DROP COLUMN title`,
		`SELECT 'ALTER TABLE posts RENAME TO x'`,
		`ALTER TABLE posts RENAME TO`,
	} {
		if r, ok := parseRename(stmt); ok {
			t.Errorf("parseRename(%q) = %+v, want no rename", stmt, r)
		}
	}
}

func TestRawSQLKeepsColumnMetaInStep(t *testing.T) {
	ctx := context.Background()
	m := NewManager(t.TempDir())
	defer m.Close()
	db, err := m.Create(ctx, "metasync1")
	if err != nil {
		t.Fatal(err)
	}
	var renamed [][2]string
	m.OnTableRename(func(ctx context.Context, ref, from, to string) {
		if ref == "metasync1" {
			renamed = append(renamed, [2]string{from, to})
		}
	})

	if _, err := db.CreateTable(ctx, TableDef{Name: "posts", Columns: []ColumnDef{
		{Name: "title", Type: KindText, Hidden: true, Rules: []string{"max:10"}},
		{Name: "body", Type: KindText, ReadOnly: true},
		{Name: "notes", Type: KindText, Hidden: true},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateTable(ctx, TableDef{Name: "tags", Columns: []ColumnDef{{Name: "label", Type: KindText, Hidden: true}}}); err != nil {
		t.Fatal(err)
	}

	run := func(sql string) {
		t.Helper()
		if _, err := db.Run(ctx, sql, nil, "sql"); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	run(`ALTER TABLE Posts RENAME COLUMN "title" TO headline`)
	run(`ALTER TABLE posts RENAME TO articles; ALTER TABLE articles DROP COLUMN notes`)

	articles, err := db.Table(ctx, "articles")
	if err != nil {
		t.Fatal(err)
	}
	if c := articles.Column("headline"); c == nil || !c.Hidden || !slices.Equal(c.Rules, []string{"max:10"}) {
		t.Fatalf("headline lost its meta: %+v", c)
	}
	if c := articles.Column("body"); c == nil || !c.ReadOnly {
		t.Fatalf("body lost its meta: %+v", c)
	}
	if len(renamed) != 1 || renamed[0] != [2]string{"posts", "articles"} {
		t.Fatalf("rename hooks saw %v", renamed)
	}

	// The usual rebuild keeps the flags of columns that survive it.
	run(`CREATE TABLE articles_new (id INTEGER PRIMARY KEY, headline TEXT, body TEXT);
INSERT INTO articles_new SELECT id, headline, body FROM articles;
DROP TABLE articles;
ALTER TABLE articles_new RENAME TO articles`)
	articles, err = db.Table(ctx, "articles")
	if err != nil {
		t.Fatal(err)
	}
	if !articles.Column("headline").Hidden || !articles.Column("body").ReadOnly {
		t.Fatalf("the rebuild lost the meta: %+v", articles.Columns)
	}

	run(`DROP TABLE tags`)
	if meta := metaRows(t, db); !slices.Equal(meta, []string{"articles.body", "articles.headline"}) {
		t.Fatalf("meta rows left: %v", meta)
	}

	// A new table with an old name starts without the old flags.
	run(`CREATE TABLE tags (label TEXT)`)
	tags, err := db.Table(ctx, "tags")
	if err != nil {
		t.Fatal(err)
	}
	if tags.Column("label").Hidden {
		t.Fatal("a dropped table's meta came back")
	}

	// A rolled back rename leaves the meta alone.
	if _, err := db.Run(ctx, `BEGIN; ALTER TABLE articles RENAME COLUMN body TO content; ROLLBACK`, nil, "sql"); err != nil {
		t.Fatal(err)
	}
	if meta := metaRows(t, db); !slices.Equal(meta, []string{"articles.body", "articles.headline"}) {
		t.Fatalf("meta after a rolled back rename: %v", meta)
	}
}

func metaRows(t *testing.T, db *DB) []string {
	t.Helper()
	rows, err := db.SQL.Query("SELECT table_name || '.' || column_name FROM " + metaTable + " ORDER BY 1")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		rows.Scan(&s)
		out = append(out, s)
	}
	return out
}
