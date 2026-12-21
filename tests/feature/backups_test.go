package feature_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/model"

	_ "modernc.org/sqlite"

	"app/backups"
	"app/database/factories"
	"app/models"
	"app/projects"
	"app/services"
)

// openSQLite saves a downloaded database and opens it with SQLite itself.
func openSQLite(t *testing.T, body string) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "download.db")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	lite, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lite.Close() })
	var check string
	if err := lite.QueryRow("PRAGMA integrity_check").Scan(&check); err != nil || check != "ok" {
		t.Fatalf("the download is not a sound SQLite database: %q %v", check, err)
	}
	return lite
}

func TestOwnersCanDownloadTheirDatabase(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref

	api.PostJSON(base+"/sql", map[string]any{"query": "create table notes (id integer primary key, body text); insert into notes (body) values ('written just before')"}).AssertOK()

	res := api.Get(base+"/database/download").AssertOK().
		AssertHeaderContains("Content-Disposition", `filename="`+f.project.Ref+"-")
	var body string
	if err := openSQLite(t, res.Body).QueryRow("SELECT body FROM notes").Scan(&body); err != nil || body != "written just before" {
		t.Fatalf("downloaded rows: %q %v", body, err)
	}

	client.ActingAs(&f.user).Get("/project/" + f.project.Ref + "/database/download").AssertOK()
	client.WithToken(f.anon).Get(base + "/database/download").AssertForbidden()

	entries, _ := os.ReadDir(filepath.Join(services.From(client.Context()).Backups.Dir(), ".downloads"))
	if len(entries) != 0 {
		t.Fatalf("downloads should not leave files behind: %v", entries)
	}
}

func TestBackupsCanBeMadeDownloadedRestoredAndDeleted(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref

	api.PostJSON(base+"/sql", map[string]any{"query": "create table notes (id integer primary key, body text); insert into notes (body) values ('kept')"}).AssertOK()
	api.GetJSON(base+"/backups").AssertOK().AssertJSONCount("", 0)
	id := api.PostJSON(base+"/backups", nil).AssertCreated().AssertJSONPath("kind", "manual").JSON[map[string]any]()["id"].(string)

	api.PostJSON(base+"/sql", map[string]any{"query": "delete from notes; alter table notes add column extra text"}).AssertOK()

	res := api.Get(base + "/backups/" + id + "/download").AssertOK()
	var n int
	if err := openSQLite(t, res.Body).QueryRow("SELECT COUNT(*) FROM notes WHERE body = 'kept'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("backup rows: %d %v", n, err)
	}
	api.Get(base + "/backups/../../x/download").AssertNotFound()
	api.Get(base + "/backups/20260101-000000.000-manual/download").AssertNotFound()

	safety := api.PostJSON(base+"/backups/"+id+"/restore", nil).AssertOK().
		AssertJSONPath("restored", id).AssertJSONPath("safety_backup.kind", "pre_restore").
		JSON[map[string]any]()["safety_backup"].(map[string]any)["id"].(string)
	api.PostJSON(base+"/sql", map[string]any{"query": "select body from notes"}).AssertOK().
		AssertJSONPath("results.0.rows.0.0", "kept")
	api.GetJSON(base+"/tables/notes").AssertOK().AssertJSONCount("columns", 2)

	// The safety backup undoes the restore.
	api.PostJSON(base+"/backups/"+safety+"/restore", nil).AssertOK()
	api.GetJSON(base+"/tables/notes").AssertOK().AssertJSONCount("columns", 3)

	api.DeleteJSON(base + "/backups/" + id).AssertNoContent()
	api.DeleteJSON(base + "/backups/" + id).AssertNotFound()
	api.GetJSON(base+"/backups").AssertOK().AssertJSONCount("", 2).AssertJSONPath("0.kind", "pre_restore")

	client.WithToken(f.anon).GetJSON(base + "/backups").AssertForbidden()
	client.WithToken(f.anon).PostJSON(base+"/backups/"+safety+"/restore", nil).AssertForbidden()
}

func TestManualBackupsAreCapped(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	for range backups.MaxManual + 2 {
		if _, err := projects.CreateBackup(client.Context(), &f.project); err != nil {
			t.Fatal(err)
		}
	}
	list, err := services.From(client.Context()).Backups.List(f.project.Ref)
	if err != nil || len(list) != backups.MaxManual {
		t.Fatalf("want %d backups, got %d (%v)", backups.MaxManual, len(list), err)
	}
}

func TestAutomaticBackupsAreOffUntilAnAdminTurnsThemOn(t *testing.T) {
	client := platform(t, admins)
	boss := client.Create(factories.User, func(u *models.User) { u.Email = "boss@example.com" })
	f := newProject(t, client)
	store := services.From(client.Context()).Backups

	client.ActingAs(&boss).Get("/admin").AssertOK().
		AssertProp("settings.backups.enabled", false).AssertProp("settings.backups.retention", 7)
	if err := client.Tick("backups:auto"); err != nil {
		t.Fatal(err)
	}
	if list, _ := store.List(f.project.Ref); len(list) != 0 {
		t.Fatalf("automatic backups ran while off: %v", list)
	}

	client.ActingAs(&f.user).PutJSON("/admin/backups", map[string]any{"enabled": true, "retention": 3}).AssertForbidden()
	client.ActingAs(&boss).PutJSON("/admin/backups", map[string]any{"enabled": true, "retention": 0}).AssertUnprocessable()
	client.ActingAs(&boss).PutJSON("/admin/backups", map[string]any{"enabled": true, "retention": 2}).AssertOK().
		AssertJSONPath("enabled", true).AssertJSONPath("retention", 2)

	if err := client.Tick("backups:auto"); err != nil {
		t.Fatal(err)
	}
	if err := client.Tick("backups:auto"); err != nil {
		t.Fatal(err)
	}
	list, _ := store.List(f.project.Ref)
	if len(list) != 1 || list[0].Kind != backups.Auto {
		t.Fatalf("want one automatic backup a day, got %v", list)
	}

	// Older backups beyond the retention are removed.
	for range 3 {
		if _, err := store.Create(client.Context(), f.project.Ref, backups.Auto, 2); err != nil {
			t.Fatal(err)
		}
	}
	if list, _ := store.List(f.project.Ref); len(list) != 2 {
		t.Fatalf("retention kept %d backups", len(list))
	}

	client.ActingAs(&f.user).Get("/project/"+f.project.Ref+"/settings").AssertOK().
		AssertInertia("Project/Settings").AssertPropCount("backups", 2).AssertProp("auto_backups.enabled", true)

	if err := projects.Delete(client.Context(), &f.project); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(store.Dir(), f.project.Ref)); !os.IsNotExist(err) {
		t.Fatalf("deleting the project should delete its backups: %v", err)
	}
}

func TestTableRenamesFollowIntoHooksAndWebhooks(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref

	api.PostJSON(base+"/tables", map[string]any{"name": "posts", "columns": []map[string]any{{"name": "title", "type": "text"}}}).AssertCreated()
	api.PostJSON(base+"/functions", map[string]any{"slug": "guard", "template": "hook", "hooks": []map[string]any{
		{"table": "posts", "event": "before_insert"}, {"table": "*", "event": "after_update"},
	}}).AssertCreated()
	api.PostJSON(base+"/webhooks", map[string]any{"url": "https://example.com/hook", "table": "posts"}).AssertCreated()

	hooks := func() (string, string) {
		t.Helper()
		fn, err := model.Query[models.Function]().WhereEq("project_id", f.project.ID).First(client.Context())
		if err != nil {
			t.Fatal(err)
		}
		wh, err := model.Query[models.Webhook]().WhereEq("project_id", f.project.ID).First(client.Context())
		if err != nil {
			t.Fatal(err)
		}
		tables := make([]string, len(fn.Hooks.V))
		for i, h := range fn.Hooks.V {
			tables[i] = h.Table
		}
		return strings.Join(tables, ","), wh.Table
	}

	api.PatchJSON(base+"/tables/posts", map[string]any{"name": "articles"}).AssertOK()
	if fn, wh := hooks(); fn != "articles,*" || wh != "articles" {
		t.Fatalf("after an API rename: hooks %s, webhook %s", fn, wh)
	}

	api.PostJSON(base+"/sql", map[string]any{"query": `ALTER TABLE "Articles" RENAME TO stories`}).AssertOK()
	if fn, wh := hooks(); fn != "stories,*" || wh != "stories" {
		t.Fatalf("after a raw SQL rename: hooks %s, webhook %s", fn, wh)
	}
}
