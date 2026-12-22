package feature_test

import (
	"testing"

	"go.laravel.com/laraveltest"

	"app/projects"
	"app/tursodb"
)

func TestRESTCreatesReadsUpdatesAndDeletesRows(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	todos(t, client, f)
	rest := client.WithToken(f.service)
	base := "/rest/v1/" + f.project.Ref + "/todos"

	rest.PostJSON(base, map[string]any{"title": "Ship it", "done": false, "priority": 3}).
		AssertCreated().AssertJSONCount("", 1).AssertJSONPath("0.title", "Ship it").AssertJSONPath("0.done", false)
	rest.PostJSON(base, []map[string]any{
		{"title": "Write docs", "done": true, "priority": 1},
		{"title": "Fix bugs", "done": false, "priority": 2},
		{"title": "Celebrate", "priority": 5},
	}).AssertCreated().AssertJSONCount("", 3)

	rest.GetJSON(base + "?select=title&order=priority.desc&limit=2").AssertOK().
		AssertExactJSON([]map[string]any{{"title": "Celebrate"}, {"title": "Ship it"}})
	rest.GetJSON(base+"?done=eq.false&order=priority").AssertOK().AssertJSONCount("", 2).AssertJSONPath("0.title", "Fix bugs")
	rest.GetJSON(base+"?priority=gte.2&priority=lt.5").AssertOK().AssertJSONCount("", 2)
	rest.GetJSON(base+"?id=in.(1,2)").AssertOK().AssertJSONCount("", 2)
	rest.GetJSON(base+"?id=not.in.(1,2)").AssertOK().AssertJSONCount("", 2)
	rest.GetJSON(base+"?done=is.null").AssertOK().AssertJSONCount("", 1).AssertJSONPath("0.title", "Celebrate")
	rest.GetJSON(base+"?title=ilike.*SHIP*").AssertOK().AssertJSONCount("", 1)
	rest.GetJSON(base+"?order=id&offset=1&limit=1").AssertOK().AssertJSONPath("0.id", 2)

	rest.GetJSON(base+"?done=eq.false&count=exact").AssertOK().AssertHeader("X-Total-Count", "2")
	rest.WithHeader("Prefer", "count=exact").GetJSON(base+"?limit=1").AssertOK().
		AssertHeader("X-Total-Count", "4").
		AssertHeader("Content-Range", "0-0/4")

	rest.GetJSON(base + "?bogus=eq.1").AssertBadRequest()
	rest.GetJSON(base + "?title=zz.1").AssertBadRequest()
	rest.GetJSON("/rest/v1/" + f.project.Ref + "/missing").AssertNotFound()
	client.WithToken(f.anon).GetJSON("/rest/v1/" + f.project.Ref + "/_tp_users").AssertNotFound()

	rest.PatchJSON(base+"?title=eq.Celebrate", map[string]any{"done": true}).AssertOK().
		AssertJSONCount("", 1).AssertJSONPath("0.done", true)
	rest.PatchJSON(base, map[string]any{"done": true}).AssertBadRequest()

	rest.DeleteJSON(base+"?done=eq.true").AssertOK().AssertJSONCount("", 2)
	rest.GetJSON(base).AssertOK().AssertJSONCount("", 2)
}

func TestRESTFindsNearestVectors(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	db := projectDB(t, client, f)
	if _, err := db.CreateTable(client.Context(), tursodb.TableDef{Name: "docs", Columns: []tursodb.ColumnDef{
		{Name: "title", Type: tursodb.KindText},
		{Name: "embedding", Type: tursodb.KindVector, Dimensions: 3},
	}}); err != nil {
		t.Fatal(err)
	}
	rest := client.WithToken(f.service)
	base := "/rest/v1/" + f.project.Ref + "/docs"
	rest.PostJSON(base, []map[string]any{
		{"title": "x", "embedding": []float64{1, 0, 0}},
		{"title": "y", "embedding": []float64{0, 1, 0}},
		{"title": "z", "embedding": []float64{0, 0, 1}},
	}).AssertCreated()

	rest.GetJSON(base+"/nearest?column=embedding&vector=[0.1,0.9,0]&k=2&select=title").AssertOK().
		AssertJSONCount("", 2).
		AssertJSONPath("0.title", "y").
		AssertJSONPath("1.title", "x")

	rest.PostJSON(base+"/nearest?title=neq.z", map[string]any{"column": "embedding", "vector": []float64{0, 0.2, 1}, "k": 5, "metric": "l2"}).AssertOK().
		AssertJSONCount("", 2).
		AssertJSONPath("0.title", "y").
		AssertJSONPathWhere("0._distance", func(d float64) bool { return d > 0 })

	rest.GetJSON(base + "/nearest?column=title&vector=[1,0,0]").AssertBadRequest()
}

func TestAnonKeysCanReadButNotWrite(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	todos(t, client, f)
	base := "/rest/v1/" + f.project.Ref + "/todos"

	client.WithToken(f.anon).GetJSON(base).AssertOK()
	client.WithToken(f.anon).PostJSON(base, map[string]any{"title": "x"}).AssertForbidden().AssertJSONPath("error.code", "forbidden")
	client.WithToken(f.anon).DeleteJSON(base + "?id=eq.1").AssertForbidden()
	client.GetJSON(base).AssertUnauthorized()
	client.WithToken("tp_sk_nope").GetJSON(base).AssertUnauthorized()
	client.WithHeader("apikey", f.anon).GetJSON(base).AssertOK()
}

func TestRESTWritesStopWhenTheStorageQuotaIsUsedUp(t *testing.T) {
	client := platform(t, map[string]string{"TIDEPOOL_DEFAULT_QUOTA_BYTES": "1"})
	f := newProject(t, client)
	todos(t, client, f)
	base := "/rest/v1/" + f.project.Ref + "/todos"

	client.WithToken(f.service).PostJSON(base, map[string]any{"title": "x"}).
		AssertStatus(507).
		AssertJSONPath("error.code", "quota_exceeded")
	client.WithToken(f.service).GetJSON(base).AssertOK()
}

func todos(t *testing.T, client *laraveltest.Client, f fixture) {
	t.Helper()
	if _, err := projectDB(t, client, f).CreateTable(client.Context(), tursodb.TableDef{Name: "todos", Columns: []tursodb.ColumnDef{
		{Name: "title", Type: tursodb.KindText, NotNull: true},
		{Name: "done", Type: tursodb.KindBoolean},
		{Name: "priority", Type: tursodb.KindInteger},
	}}); err != nil {
		t.Fatal(err)
	}
}

func projectDB(t *testing.T, client *laraveltest.Client, f fixture) *tursodb.DB {
	t.Helper()
	db, err := projects.DB(client.Context(), &f.project)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestTheRESTRootIsTheOpenAPIDocument(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	todos(t, client, f)

	client.WithToken(f.anon).GetJSON("/rest/v1/"+f.project.Ref+"/").AssertOK().AssertJSONPathWhere("openapi", func(v string) bool { return v != "" })
	client.WithToken(f.anon).GetJSON("/rest/v1/" + f.project.Ref).AssertOK()
}

func TestUpdatesAndDeletesRefusePaging(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	todos(t, client, f)
	c := client.WithToken(f.service)
	url := "/rest/v1/" + f.project.Ref + "/todos"
	c.PostJSON(url, map[string]any{"title": "a"}).AssertCreated()

	c.DeleteJSON(url + "?limit=1").AssertBadRequest()
	c.PatchJSON(url+"?order=id&limit=1", map[string]any{"title": "b"}).AssertBadRequest()
	c.GetJSON(url).AssertOK().AssertJSONCount("", 1).AssertJSONPath("0.title", "a")
}
