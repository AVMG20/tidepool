package feature_test

import (
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"app/models"
	"app/projects"
	"app/tursodb"
)

// blog creates people, posts, comments and tags linked by foreign keys, and
// returns the REST base path.
func blog(t *testing.T, client *laraveltest.Client, f fixture) string {
	t.Helper()
	pdb := projectDB(t, client, f)
	for _, stmt := range []string{
		`CREATE TABLE people (id INTEGER PRIMARY KEY, name TEXT, email TEXT)`,
		`CREATE TABLE posts (id INTEGER PRIMARY KEY, title TEXT, author_id INTEGER REFERENCES people(id), editor_id INTEGER REFERENCES people(id), embedding F32_BLOB(2))`,
		`CREATE TABLE comments (id INTEGER PRIMARY KEY, body TEXT, approved INTEGER, post_id INTEGER REFERENCES posts(id) ON DELETE CASCADE, person_id INTEGER REFERENCES people(id), parent_id INTEGER REFERENCES comments(id))`,
		`CREATE TABLE post_details (post_id INTEGER PRIMARY KEY REFERENCES posts(id), summary TEXT)`,
		`CREATE TABLE tags (id INTEGER PRIMARY KEY, name TEXT)`,
		`CREATE TABLE post_tags (post_id INTEGER REFERENCES posts(id), tag_id INTEGER REFERENCES tags(id), PRIMARY KEY (post_id, tag_id))`,
		`CREATE TABLE friends (id INTEGER PRIMARY KEY, person_id INTEGER REFERENCES people(id), friend_id INTEGER REFERENCES people(id))`,
		`INSERT INTO people VALUES (1, 'Ada', 'ada@example.com'), (2, 'Bob', 'bob@example.com')`,
		`INSERT INTO posts VALUES (1, 'First', 1, 2, vector32('[1,0]')), (2, 'Second', 2, NULL, vector32('[0,1]')), (3, 'Quiet', NULL, NULL, NULL)`,
		`INSERT INTO comments VALUES (1, 'one', 1, 1, 2, NULL), (2, 'two', 0, 1, 1, 1), (3, 'three', 1, 1, 2, 1), (4, 'four', 0, 2, 1, NULL), (5, 'loose', 1, NULL, NULL, NULL)`,
		`INSERT INTO post_details VALUES (1, 'About the first')`,
		`INSERT INTO tags VALUES (1, 'go'), (2, 'sql'), (3, 'unused')`,
		`INSERT INTO post_tags VALUES (1, 2), (1, 1), (2, 1)`,
		`INSERT INTO friends VALUES (1, 1, 2)`,
	} {
		if _, err := pdb.Run(client.Context(), stmt, nil, "sql"); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	return "/rest/v1/" + f.project.Ref
}

type row = map[string]any

func TestSelectReturnsRelatedRows(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	rest := blog(t, client, f)
	api := client.WithToken(f.service)

	for _, c := range []struct {
		name, path string
		want       any
	}{
		{"a post with its comments", "/posts?id=eq.1&select=title,comments(id,body)",
			[]row{{"title": "First", "comments": []row{{"id": 1, "body": "one"}, {"id": 2, "body": "two"}, {"id": 3, "body": "three"}}}}},
		{"no comments is an empty list", "/posts?id=eq.3&select=title,comments(id)", []row{{"title": "Quiet", "comments": []row{}}}},
		{"a comment with its post", "/comments?id=in.(4,5)&select=body,posts(title)",
			[]row{{"body": "four", "posts": row{"title": "Second"}}, {"body": "loose", "posts": nil}}},
		{"by foreign key column, renamed", "/comments?id=eq.1&select=id,post:post_id(title)", []row{{"id": 1, "post": row{"title": "First"}}}},
		{"picked by foreign key", "/posts?id=eq.1&select=id,author:people!author_id(name),editor:people!editor_id(name)",
			[]row{{"id": 1, "author": row{"name": "Ada"}, "editor": row{"name": "Bob"}}}},
		{"nested", "/people?id=eq.1&select=name,posts!author_id(title,comments(body,by:people(name)))",
			[]row{{"name": "Ada", "posts": []row{{"title": "First", "comments": []row{
				{"body": "one", "by": row{"name": "Bob"}}, {"body": "two", "by": row{"name": "Ada"}}, {"body": "three", "by": row{"name": "Bob"}}}}}}}},
		{"every column beside them", "/tags?id=eq.2&select=*,posts(id)", []row{{"id": 2, "name": "sql", "posts": []row{{"id": 1}}}}},
		{"a unique foreign key is one row", "/posts?id=in.(1,2)&select=id,post_details(summary)",
			[]row{{"id": 1, "post_details": row{"summary": "About the first"}}, {"id": 2, "post_details": nil}}},
		{"replies and parent in one table", "/comments?id=in.(1,2)&select=id,comments(id),parent:parent_id(id)",
			[]row{{"id": 1, "comments": []row{{"id": 2}, {"id": 3}}, "parent": nil}, {"id": 2, "comments": []row{}, "parent": row{"id": 1}}}},
		{"many-to-many", "/posts?select=id,tags(name)&tags.order=name",
			[]row{{"id": 1, "tags": []row{{"name": "go"}, {"name": "sql"}}}, {"id": 2, "tags": []row{{"name": "go"}}}, {"id": 3, "tags": []row{}}}},
		{"many-to-many in one table", "/people?select=id,friends:people!friend_id(name)",
			[]row{{"id": 1, "friends": []row{{"name": "Bob"}}}, {"id": 2, "friends": []row{}}}},
		{"counts", "/posts?select=id,comments(count),tags(count)", []row{
			{"id": 1, "comments": []row{{"count": 3}}, "tags": []row{{"count": 2}}},
			{"id": 2, "comments": []row{{"count": 1}}, "tags": []row{{"count": 1}}},
			{"id": 3, "comments": []row{{"count": 0}}, "tags": []row{{"count": 0}}}}},
		{"a filtered count", "/posts?id=eq.1&select=comments(count)&comments.approved=eq.1", []row{{"comments": []row{{"count": 2}}}}},
		{"the latest per row", "/posts?select=id,comments(id)&comments.order=id.desc&comments.limit=2",
			[]row{{"id": 1, "comments": []row{{"id": 3}, {"id": 2}}}, {"id": 2, "comments": []row{{"id": 4}}}, {"id": 3, "comments": []row{}}}},
		{"paged per row", "/posts?id=lt.3&select=id,comments(id),tags(id)&comments.offset=1&comments.limit=1&tags.limit=1&tags.order=id.desc",
			[]row{{"id": 1, "comments": []row{{"id": 2}}, "tags": []row{{"id": 2}}}, {"id": 2, "comments": []row{}, "tags": []row{{"id": 1}}}}},
		{"filtered related rows keep every row", "/posts?select=id,comments(id)&comments.approved=eq.1",
			[]row{{"id": 1, "comments": []row{{"id": 1}, {"id": 3}}}, {"id": 2, "comments": []row{}}, {"id": 3, "comments": []row{}}}},
		{"only rows with a match", "/posts?select=id,comments!inner(id)&comments.approved=eq.0",
			[]row{{"id": 1, "comments": []row{{"id": 2}}}, {"id": 2, "comments": []row{{"id": 4}}}}},
		{"only rows with a nested match", "/people?select=id,posts!author_id!inner(id,tags!inner(id))&posts.tags.name=eq.sql",
			[]row{{"id": 1, "posts": []row{{"id": 1, "tags": []row{{"id": 2}}}}}}},
		{"only rows without", "/posts?select=id,comments(id)&comments=is.null", []row{{"id": 3, "comments": []row{}}}},
		{"only rows without one", "/comments?select=id,posts(id)&posts=is.null", []row{{"id": 5, "posts": nil}}},
		{"only rows with", "/tags?select=id,posts(id)&posts=not.is.null&order=id.desc&limit=1", []row{{"id": 2, "posts": []row{{"id": 1}}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			api.GetJSON(rest + c.path).AssertOK().AssertExactJSON(c.want)
		})
	}

	api.GetJSON(rest+"/posts?select=id,comments!inner(id)&count=exact&limit=1").AssertOK().AssertJSONCount("", 1).AssertHeader("X-Total-Count", "2")
	api.PostJSON(rest+"/posts/nearest?comments.limit=1", row{"column": "embedding", "vector": []float64{1, 0}, "k": 1, "select": "title,comments(id)"}).
		AssertOK().AssertJSONPath("0.title", "First").AssertJSONCount("0.comments", 1)
}

func TestSelectExplainsRelationsItCannotFollow(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	rest := blog(t, client, f)
	api := client.WithToken(f.service)

	for path, want := range map[string]string{
		"/posts?select=people(name)":                         "people!author_id(...) or people!editor_id(...)",
		"/posts?select=people!nope(name)":                    "no foreign key matches !nope",
		"/tags?select=people(name)":                          "no foreign key links",
		"/posts?select=nope(id)":                             "nope",
		"/posts?select=id,comments(nope)":                    "nope",
		"/posts?select=id,comments(id":                       "parentheses",
		"/posts?select=id,comments(id),comments(body)":       "selected twice",
		"/posts?select=id,title:comments(id),title":          "selected twice",
		"/comments?select=posts(count)":                      "nothing to count",
		"/posts?comments.id=eq.1":                            "add comments(...)",
		"/posts?select=id,comments(id)&comments=eq.1":        "holds related rows",
		"/posts?select=id,comments(id)&comments.order=nope":  "nope",
		"/posts?select=id,comments(id)&comments.limit=x":     "comments.limit",
		"/posts?select=id,comments(id)&comments.limit=0":     "comments.limit",
		"/posts?select=*,nope":                               "nope",
		"/posts?select=comments(posts(comments(posts(id))))": "nested 3 deep",
		"/posts?select=_tp_users(id)":                        "_tp_users",
	} {
		api.GetJSON(rest+path).AssertBadRequest().
			AssertJSONPathWhere("error.message", func(m string) bool { return strings.Contains(m, want) || !t.Failed() && failf(t, path, m) })
	}
}

func failf(t *testing.T, path, message string) bool {
	t.Helper()
	t.Errorf("%s: %s", path, message)
	return false
}

func TestRelatedRowsAreCapped(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	rest := blog(t, client, f)
	api := client.WithToken(f.service)
	if _, err := projectDB(t, client, f).Run(client.Context(), `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 200) INSERT INTO comments (body, post_id) SELECT 'x', 3 FROM n`, nil, "sql"); err != nil {
		t.Fatal(err)
	}

	api.GetJSON(rest+"/posts?id=eq.3&select=comments(id)").AssertOK().AssertJSONCount("0.comments", 200)
	// One large post, repeated in each of its comments.
	api.PatchJSON(rest+"/posts?id=eq.3&select=id", row{"title": strings.Repeat("x", 200<<10)}).AssertOK()
	api.GetJSON(rest + "/comments?post_id=eq.3&limit=50&select=posts(title)").AssertOK()
	api.GetJSON(rest+"/comments?post_id=eq.3&limit=200&select=posts(title)").AssertBadRequest().
		AssertJSONPathWhere("error.message", func(m string) bool { return strings.Contains(m, "20 MB") })
	// 200 comments, each with its post, each with 200 comments again.
	api.GetJSON(rest+"/posts?id=eq.3&select=comments(posts(comments(id)))").AssertBadRequest().
		AssertJSONPathWhere("error.message", func(m string) bool { return strings.Contains(m, "related rows") })
}

func TestRelationsFollowEveryKindOfKey(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	rest := blog(t, client, f)
	api := client.WithToken(f.service)
	for _, stmt := range []string{
		`CREATE UNIQUE INDEX one_pinned ON comments (post_id) WHERE approved = 7`,
		`CREATE TABLE teams ("teamId" TEXT PRIMARY KEY, name TEXT)`,
		`CREATE TABLE players (id INTEGER PRIMARY KEY, "teamRef" TEXT REFERENCES teams("teamId"))`,
		`INSERT INTO teams VALUES ('a', 'Crabs')`,
		`INSERT INTO players VALUES (1, 'a')`,
		`CREATE TABLE orders (id INTEGER PRIMARY KEY, buyer_id INTEGER REFERENCES people(id), seller_id INTEGER REFERENCES people(id), tag_id INTEGER REFERENCES tags(id))`,
		`INSERT INTO orders VALUES (1, 1, 2, 3)`,
		`CREATE TABLE "my.links" (post_id INTEGER REFERENCES posts(id))`,
		`CREATE TABLE days (at DATETIME PRIMARY KEY, day DATE UNIQUE)`,
		`CREATE TABLE shifts (id INTEGER PRIMARY KEY, day_at DATETIME REFERENCES days(at), day DATE REFERENCES days(day), started DATETIME)`,
		`INSERT INTO days VALUES ('2026-01-02 10:00:00', '2026-01-02')`,
		`INSERT INTO shifts VALUES (1, '2026-01-02 10:00:00', '2026-01-02', '2026-01-02 11:00:00')`,
		`CREATE TABLE codes (code TEXT COLLATE NOCASE PRIMARY KEY)`,
		`CREATE TABLE uses (id INTEGER PRIMARY KEY, code TEXT REFERENCES codes(code), post TEXT REFERENCES posts(id), flag BOOLEAN REFERENCES tags(id))`,
		`INSERT INTO codes VALUES ('Ada')`,
		`INSERT INTO uses VALUES (1, 'ada', '01', 1)`,
		`CREATE TABLE tenants (id INTEGER PRIMARY KEY, name TEXT)`,
		`CREATE TABLE docs (tenant_id INTEGER, doc_id INTEGER, PRIMARY KEY (tenant_id, doc_id))`,
		`CREATE TABLE pages (id INTEGER PRIMARY KEY, tenant_id INTEGER, doc_id INTEGER, FOREIGN KEY (tenant_id, doc_id) REFERENCES docs(tenant_id, doc_id), FOREIGN KEY (tenant_id) REFERENCES tenants(id))`,
		`INSERT INTO tenants VALUES (1, 'Acme')`,
		`INSERT INTO docs VALUES (1, 1)`,
		`INSERT INTO pages VALUES (1, 1, 1)`,
	} {
		if _, err := projectDB(t, client, f).Run(client.Context(), stmt, nil, "sql"); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}

	for path, want := range map[string]any{
		"/posts?id=eq.2&select=comments(id)":                                                    []row{{"comments": []row{{"id": 4}}}},
		"/players?select=id,teams(name),team:teamRef(name)":                                     []row{{"id": 1, "teams": row{"name": "Crabs"}, "team": row{"name": "Crabs"}}},
		"/teams?select=name,players(id)":                                                        []row{{"name": "Crabs", "players": []row{{"id": 1}}}},
		"/people?select=id,bought:tags!buyer_id(name),sold:tags!seller_id(name)":                []row{{"id": 1, "bought": []row{{"name": "unused"}}, "sold": []row{}}, {"id": 2, "bought": []row{}, "sold": []row{{"name": "unused"}}}},
		"/posts?id=eq.2&select=tags!post_tags(id)":                                              []row{{"tags": []row{{"id": 1}}}},
		"/days?select=a:shifts!day_at(id),b:shifts!day(id),n:shifts!day(count)":                 []row{{"a": []row{{"id": 1}}, "b": []row{{"id": 1}}, "n": []row{{"count": 1}}}},
		"/shifts?select=day_at(day)":                                                            []row{{"day_at": row{"day": "2026-01-02"}}},
		"/uses?select=code(code),posts(id),tags(id)":                                            []row{{"code": row{"code": "Ada"}, "posts": row{"id": 1}, "tags": row{"id": 1}}},
		"/pages?select=tenants(name)":                                                           []row{{"tenants": row{"name": "Acme"}}},
		"/tags?id=eq.1&select=uses(id),posts!post_tags(id)&posts.limit=1&posts.offset=99999999": []row{{"uses": []row{{"id": 1}}, "posts": []row{}}},
	} {
		api.GetJSON(rest + path).AssertOK().AssertExactJSON(want)
	}
	api.GetJSON(rest+"/people?select=tags(id)").AssertBadRequest().
		AssertJSONPathWhere("error.message", func(m string) bool { return strings.Contains(m, "tags!buyer_id(...) or tags!seller_id(...)") })

	// Values look the same whether or not the related rows are limited.
	all := api.GetJSON(rest + "/days?select=shifts!day(*)").AssertOK().JSON[any]()
	api.GetJSON(rest + "/days?select=shifts!day(*)&shifts.limit=1").AssertOK().AssertExactJSON(all)
}

func TestManyLinksCanBeCountedAndLimited(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	rest := blog(t, client, f)
	api := client.WithToken(f.service)
	for _, stmt := range []string{
		`WITH RECURSIVE n(i) AS (SELECT 100 UNION ALL SELECT i+1 FROM n WHERE i < 12099) INSERT INTO posts (id, title) SELECT i, 'x' FROM n`,
		`INSERT INTO post_tags SELECT id, 3 FROM posts WHERE id >= 100`,
	} {
		if _, err := projectDB(t, client, f).Run(client.Context(), stmt, nil, "sql"); err != nil {
			t.Fatal(err)
		}
	}
	api.GetJSON(rest + "/tags?id=eq.3&select=posts(count)").AssertOK().AssertExactJSON([]row{{"posts": []row{{"count": 12000}}}})
	api.GetJSON(rest + "/tags?id=eq.3&select=posts(id)&posts.limit=2&posts.order=id.desc").AssertOK().AssertExactJSON([]row{{"posts": []row{{"id": 12099}, {"id": 12098}}}})
	api.GetJSON(rest + "/tags?id=eq.3&select=posts(id)").AssertBadRequest()
}

func TestWritesReturnTheSelectedColumnsAndRelatedRows(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	rest := blog(t, client, f)
	api := client.WithToken(f.service)

	api.PostJSON(rest+"/comments?select=id,posts(title)", row{"body": "new", "post_id": 2}).
		AssertCreated().AssertExactJSON([]row{{"id": 6, "posts": row{"title": "Second"}}})
	api.PatchJSON(rest+"/comments?id=eq.6&select=body", row{"body": "newer"}).AssertOK().AssertExactJSON([]row{{"body": "newer"}})
	api.PostJSON(rest+"/comments?select=nope(id)", row{"body": "refused"}).AssertBadRequest()
	api.GetJSON(rest+"/comments?body=eq.refused").AssertOK().AssertJSONCount("", 0)
	api.DeleteJSON(rest + "/comments?id=eq.6&select=id,comments(id)&comments.id=eq.1").AssertBadRequest()
	api.DeleteJSON(rest + "/comments?id=eq.6&select=id").AssertOK().AssertExactJSON([]row{{"id": 6}})

	// Reading related rows takes the right to read.
	_, key, err := projects.CreateToken(client.Context(), &f.project, projects.NewToken{Name: "writer", Role: models.RoleAnon, Scopes: []string{models.ScopeDataWrite}})
	if err != nil {
		t.Fatal(err)
	}
	writer := client.WithToken(key)
	writer.PostJSON(rest+"/comments?select=id,people(*)", row{"person_id": 1}).AssertForbidden()
	writer.PostJSON(rest+"/comments?select=id", row{"person_id": 1}).AssertCreated()
}

func TestRelatedRowsKeepTheirAccessRules(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	rest := blog(t, client, f)
	api, anon := client.WithToken(f.service), client.WithToken(f.anon)
	base := "/api/v1/projects/" + f.project.Ref
	bobJWT, bobID := endUser(t, client, f, "bob@example.com")
	bob := client.WithToken(bobJWT)

	api.PatchJSON(base+"/tables/people/columns/email", row{"hidden": true}).AssertOK()
	anon.GetJSON(rest + "/posts?id=eq.1&select=author:people!author_id(*)").AssertOK().AssertExactJSON([]row{{"author": row{"id": 1, "name": "Ada"}}})
	anon.GetJSON(rest + "/posts?select=author:people!author_id(email)").AssertBadRequest()
	anon.GetJSON(rest + "/posts?select=id,author:people!author_id!inner(id)&author.email=eq.ada@example.com").AssertBadRequest()
	anon.GetJSON(rest + "/posts?select=id,author:people!author_id(id)&author.order=email").AssertBadRequest()

	// A hidden foreign key can't be followed.
	api.PatchJSON(base+"/tables/posts/columns/editor_id", row{"hidden": true}).AssertOK()
	anon.GetJSON(rest + "/posts?select=people!editor_id(name)").AssertBadRequest()
	anon.GetJSON(rest+"/posts?id=eq.1&select=people(name)").AssertOK().AssertJSONPath("0.people.name", "Ada")
	api.GetJSON(rest + "/posts?id=eq.1&select=people!editor_id(name)").AssertOK().AssertExactJSON([]row{{"people": row{"name": "Bob"}}})

	pdb := projectDB(t, client, f)
	for _, def := range []tursodb.TableDef{
		{Name: "notes", Columns: []tursodb.ColumnDef{{Name: "post_id", Type: tursodb.KindInteger, References: &tursodb.Reference{Table: "posts", Column: "id"}}, {Name: "user_id", Type: tursodb.KindText, Owner: true}}},
		{Name: "labels", Columns: []tursodb.ColumnDef{{Name: "name", Type: tursodb.KindText}}},
		{Name: "post_labels", Columns: []tursodb.ColumnDef{
			{Name: "post_id", Type: tursodb.KindInteger, References: &tursodb.Reference{Table: "posts", Column: "id"}},
			{Name: "label_id", Type: tursodb.KindInteger, References: &tursodb.Reference{Table: "labels", Column: "id"}},
			{Name: "user_id", Type: tursodb.KindText, Owner: true}}},
	} {
		if _, err := pdb.CreateTable(client.Context(), def); err != nil {
			t.Fatal(err)
		}
	}
	api.PostJSON(rest+"/notes", []row{{"post_id": 1, "user_id": bobID}, {"post_id": 1, "user_id": "ada"}, {"post_id": 2, "user_id": "ada"}}).AssertCreated()
	api.PostJSON(rest+"/labels", []row{{"name": "mine"}, {"name": "hers"}}).AssertCreated()
	api.PostJSON(rest+"/post_labels", []row{{"post_id": 1, "label_id": 1, "user_id": bobID}, {"post_id": 1, "label_id": 2, "user_id": "ada"}}).AssertCreated()

	// Owned rows stay private in lists, counts, filters and link tables.
	bob.GetJSON(rest + "/posts?id=lt.3&select=id,notes(id),n:notes(count),labels(name)").AssertOK().AssertExactJSON([]row{
		{"id": 1, "notes": []row{{"id": 1}}, "n": []row{{"count": 1}}, "labels": []row{{"name": "mine"}}},
		{"id": 2, "notes": []row{}, "n": []row{{"count": 0}}, "labels": []row{}}})
	bob.GetJSON(rest + "/posts?select=id,notes!inner(id)").AssertOK().AssertExactJSON([]row{{"id": 1, "notes": []row{{"id": 1}}}})
	bob.GetJSON(rest + "/posts?select=id,notes(id)&notes=is.null").AssertOK().AssertExactJSON([]row{{"id": 2, "notes": []row{}}, {"id": 3, "notes": []row{}}})
	bob.GetJSON(rest + "/posts?select=id,labels!inner(id)&labels.name=eq.hers").AssertOK().AssertExactJSON([]row{})
	anon.GetJSON(rest + "/posts?id=eq.1&select=notes(id),labels(id)").AssertOK().AssertExactJSON([]row{{"notes": []row{}, "labels": []row{}}})

	// So do rows a before_select hook leaves out or denies.
	hook := func(slug, table, body string) {
		api.PostJSON(base+"/functions", row{"slug": slug, "http": false, "hooks": []row{{"table": table, "event": "before_select"}},
			"source": "package main\n\nimport \"tidepool\"\n\nfunc Hook(ctx *tidepool.Context, w *tidepool.Write) error {\n\t" + body + "\n}\n"}).
			AssertCreated().AssertJSONPath("build_error", nil)
	}
	hook("approved-only", "comments", "w.Where(\"approved\", 1)\n\treturn nil")
	hook("no-tags", "tags", "return tidepool.Reject(403, \"tags are private\")")
	anon.GetJSON(rest + "/posts?id=lt.3&select=id,comments(id),n:comments(count)").AssertOK().AssertExactJSON([]row{
		{"id": 1, "comments": []row{{"id": 1}, {"id": 3}}, "n": []row{{"count": 2}}}, {"id": 2, "comments": []row{}, "n": []row{{"count": 0}}}})
	anon.GetJSON(rest+"/posts?select=id,tags(name)").AssertForbidden().AssertJSONPath("error.message", "tags are private")
	anon.GetJSON(rest + "/posts?select=id").AssertOK()
}

func TestMCPReadsRelatedRows(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	blog(t, client, f)
	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.service}

	text, failed := m.call("select_rows", row{
		"table": "posts", "columns": []string{"title", "comments!inner(id, body)", "tags(count)"},
		"filters": []row{{"column": "comments.approved", "op": "eq", "value": 1}}, "order": []row{{"column": "comments.id", "desc": true}},
	})
	if want := `{"rows":[{"comments":[{"body":"three","id":3},{"body":"one","id":1}],"tags":[{"count":2}],"title":"First"}]}`; failed || strings.Join(strings.Fields(text), "") != want {
		t.Fatalf("select_rows: %s", text)
	}
	if text, failed = m.call("vector_search", row{"table": "posts", "column": "embedding", "vector": []float64{0, 1}, "k": 1, "columns": []string{"id", "comments(id)"}}); failed || !strings.Contains(text, "comments") {
		t.Fatalf("vector_search: %s", text)
	}
}
