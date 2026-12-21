package feature_test

import (
	"testing"
)

func TestTablesAndColumnsAreManagedThroughTheAPI(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref

	api.PostJSON(base+"/tables", map[string]any{
		"name":       "posts",
		"timestamps": true,
		"columns": []map[string]any{
			{"name": "title", "type": "text", "not_null": true},
			{"name": "embedding", "type": "vector", "dimensions": 3},
		},
	}).AssertCreated().AssertJSONPath("name", "posts").AssertJSONCount("columns", 5).
		AssertJSONPath("columns.3.name", "created_at").AssertJSONPath("columns.4.name", "updated_at")

	api.PostJSON(base+"/tables", map[string]any{"name": "bad name"}).AssertBadRequest().AssertJSONPath("error.code", "bad_request")
	api.GetJSON(base+"/tables").AssertOK().AssertJSONCount("", 1)
	api.GetJSON(base + "/tables/missing").AssertNotFound()

	api.PostJSON(base+"/tables/posts/columns", map[string]any{"name": "views", "type": "integer", "default": "0"}).
		AssertCreated().AssertJSONCount("columns", 6)
	api.PatchJSON(base+"/tables/posts/columns/views", map[string]any{"name": "hits"}).
		AssertOK().AssertJSONPath("columns.5.name", "hits")
	api.PatchJSON(base+"/tables/posts/columns/hits", map[string]any{"type": "real"}).
		AssertOK().AssertJSONPath("columns.5.kind", "real").AssertJSONPath("columns.5.name", "hits")
	api.DeleteJSON(base+"/tables/posts/columns/hits").AssertOK().AssertJSONCount("columns", 5)

	api.PostJSON(base+"/tables/posts/indexes", map[string]any{"columns": []string{"title"}, "unique": true}).
		AssertCreated().AssertJSONPath("indexes.0.name", "posts_title_idx")
	api.DeleteJSON(base + "/indexes/posts_title_idx").AssertNoContent()
	api.DeleteJSON(base + "/indexes/posts_title_idx").AssertNotFound()

	api.PatchJSON(base+"/tables/posts", map[string]any{"name": "articles"}).AssertOK().AssertJSONPath("name", "articles")
	api.DeleteJSON(base + "/tables/articles").AssertNoContent()
	api.GetJSON(base+"/tables").AssertOK().AssertJSONCount("", 0)
}

func TestSQLRunsAgainstTheProjectDatabase(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref

	api.PostJSON(base+"/sql", map[string]any{"query": "create table notes (id integer primary key, body text); insert into notes (body) values ('a'), ('b'); select count(*) as n from notes"}).
		AssertOK().
		AssertJSONCount("results", 3).
		AssertJSONPath("results.1.rows_affected", 2).
		AssertJSONPath("results.2.columns", []string{"n"}).
		AssertJSONPath("results.2.rows.0.0", 2)

	api.PostJSON(base+"/sql", map[string]any{"query": "select body from notes where id = ?", "params": []any{2}}).
		AssertOK().AssertJSONPath("results.0.rows.0.0", "b")

	api.PostJSON(base+"/sql", map[string]any{"query": "select 1; select * from nope"}).
		AssertBadRequest().
		AssertJSONPath("error.statement_index", 1).
		AssertJSONCount("results", 1)

	client.WithToken(f.anon).PostJSON(base+"/sql", map[string]any{"query": "select 1"}).AssertForbidden()

	id := api.PostJSON(base+"/queries", map[string]any{"name": "Count", "sql": "select count(*) from notes"}).AssertCreated().JSON[map[string]any]()["id"].(float64)
	api.PatchJSON(base+"/queries/"+itoa(int64(id)), map[string]any{"name": "Total"}).AssertOK().AssertJSONPath("name", "Total")
	api.GetJSON(base+"/queries").AssertOK().AssertJSONCount("", 1)
	api.DeleteJSON(base + "/queries/" + itoa(int64(id))).AssertNoContent()
}

func TestTheDashboardJWTCanUseTheManagementAPI(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)

	jwt := client.ActingAs(&f.user).Get("/project/" + f.project.Ref + "/database").AssertOK().Prop[string]("token")

	client.WithToken(jwt).GetJSON("/api/v1/projects/" + f.project.Ref + "/tables").AssertOK()
	client.WithToken(jwt).GetJSON("/api/v1/projects/"+f.project.Ref+"/tokens").AssertOK().AssertJSONCount("", 2)
	client.WithToken(jwt).PostJSON("/api/v1/projects/"+f.project.Ref+"/sql", map[string]any{"query": "select 1"}).AssertOK()
}
