package feature_test

import (
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"

	"app/tursodb"
)

func TestEndUsersOnlyReachTheirOwnFolderByDefault(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	client.WithToken(f.service).PostJSON("/api/v1/projects/"+f.project.Ref+"/buckets", map[string]any{"name": "docs"}).AssertCreated().
		AssertJSONPath("read_access", "owner").
		AssertJSONPath("write_access", "owner").
		AssertJSONPath("public", false)
	adaJWT, ada := endUser(t, client, f, "ada@example.com")
	bobJWT, bob := endUser(t, client, f, "bob@example.com")
	files := "/storage/v1/" + f.project.Ref + "/object/docs/"

	client.WithToken(adaJWT).PutBody(files+ada+"/notes.txt", "text/plain", []byte("ada's")).AssertOK()
	client.WithToken(adaJWT).PutBody(files+bob+"/planted.txt", "text/plain", []byte("x")).AssertForbidden().
		AssertJSONPath("error.message", `bucket "docs" only lets signed-in users write files in their own folder: use a path that starts with the user's id, "{user_id}/..."`)
	client.WithToken(adaJWT).PutBody(files+"shared.txt", "text/plain", []byte("x")).AssertForbidden()

	client.WithToken(adaJWT).Get(files + ada + "/notes.txt").AssertOK().AssertSee("ada's")
	client.WithToken(bobJWT).Get(files + ada + "/notes.txt").AssertForbidden()
	client.WithToken(bobJWT).PutBody(files+ada+"/notes.txt", "text/plain", []byte("overwritten")).AssertForbidden()
	client.WithToken(bobJWT).Delete(files + ada + "/notes.txt").AssertForbidden()
	client.WithToken(f.anon).Get(files + ada + "/notes.txt").AssertForbidden()
	client.WithToken(f.anon).PutBody(files+"anon.txt", "text/plain", []byte("x")).AssertForbidden()
	client.Get(files + ada + "/notes.txt").AssertUnauthorized()
	client.PutBody(files+"nokey.txt", "text/plain", []byte("x")).AssertUnauthorized()

	client.WithToken(f.service).Get(files + ada + "/notes.txt").AssertOK().AssertSee("ada's")
	client.WithToken(f.service).PutBody(files+"shared.txt", "text/plain", []byte("from the server")).AssertOK()
	client.WithToken(adaJWT).Delete(files + ada + "/notes.txt").AssertNoContent()
	client.AssertDatabaseCount("storage_objects", 1)
}

func TestBucketsCanLetAnySignedInUserOrOnlyTheServiceRoleIn(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	bucket := "/api/v1/projects/" + f.project.Ref + "/buckets"
	api.PostJSON(bucket, map[string]any{"name": "shared", "read_access": "authenticated", "write_access": "authenticated"}).AssertCreated()
	adaJWT, ada := endUser(t, client, f, "ada@example.com")
	bobJWT, _ := endUser(t, client, f, "bob@example.com")
	files := "/storage/v1/" + f.project.Ref + "/object/shared/"

	client.WithToken(adaJWT).PutBody(files+"board.txt", "text/plain", []byte("v1")).AssertOK()
	client.WithToken(bobJWT).Get(files + "board.txt").AssertOK().AssertSee("v1")
	client.WithToken(bobJWT).PutBody(files+"board.txt", "text/plain", []byte("v2")).AssertOK()
	client.WithToken(f.anon).Get(files + "board.txt").AssertForbidden()

	api.PatchJSON(bucket+"/shared", map[string]any{"read_access": "service", "write_access": "service"}).AssertOK().
		AssertJSONPath("read_access", "service")
	client.WithToken(adaJWT).Get(files + "board.txt").AssertForbidden()
	client.WithToken(adaJWT).PutBody(files+ada+"/mine.txt", "text/plain", []byte("x")).AssertForbidden()
	api.Get(files + "board.txt").AssertOK().AssertSee("v2")

	api.PatchJSON(bucket+"/shared", map[string]any{"read_access": "everyone"}).AssertBadRequest()
	api.PatchJSON(bucket+"/shared", map[string]any{"write_access": "public"}).AssertBadRequest()
	api.PatchJSON(bucket+"/shared", map[string]any{"public": true}).AssertOK().
		AssertJSONPath("read_access", "public").
		AssertJSONPath("public", true)
	client.Get(files + "board.txt").AssertOK()
	client.WithToken(f.anon).PutBody(files+"board.txt", "text/plain", []byte("x")).AssertForbidden()
}

func TestEndUserUploadsAreRateLimited(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	client.WithToken(f.service).PostJSON("/api/v1/projects/"+f.project.Ref+"/buckets", map[string]any{"name": "docs", "user_uploads_per_minute": 3}).AssertCreated()
	jwt, id := endUser(t, client, f, "ada@example.com")
	files := "/storage/v1/" + f.project.Ref + "/object/docs/" + id + "/"

	for _, name := range []string{"a", "b", "c"} {
		client.WithToken(jwt).PutBody(files+name+".txt", "text/plain", []byte(name)).AssertOK()
	}
	res := client.WithToken(jwt).PutBody(files+"d.txt", "text/plain", []byte("d")).
		AssertTooManyRequests().
		AssertJSONPath("error.code", "too_many_requests")
	if res.Header.Get("Retry-After") == "" {
		t.Fatal("a throttled upload should say when to retry")
	}
	if msg := res.JSON[map[string]any]()["error"].(map[string]any)["message"].(string); !strings.Contains(msg, "3 per minute per user") {
		t.Fatalf("the error should name the limit, got %q", msg)
	}
	client.WithToken(f.service).PutBody(files+"server.txt", "text/plain", []byte("s")).AssertOK()

	client.Travel(time.Minute)
	client.WithToken(jwt).PutBody(files+"d.txt", "text/plain", []byte("d")).AssertOK()
}

func TestEndUsersCanKeepALimitedNumberOfFilesAndBytes(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	bucket := "/api/v1/projects/" + f.project.Ref + "/buckets"
	api.PostJSON(bucket, map[string]any{"name": "docs", "max_objects_per_user": 2}).AssertCreated().
		AssertJSONPath("max_objects_per_user", 2).
		AssertJSONPath("user_uploads_per_minute", nil)
	jwt, id := endUser(t, client, f, "ada@example.com")
	user := client.WithToken(jwt)
	files := "/storage/v1/" + f.project.Ref + "/object/docs/" + id + "/"

	user.PutBody(files+"a.txt", "text/plain", []byte("aaaa")).AssertOK()
	user.PutBody(files+"b.txt", "text/plain", []byte("bbbb")).AssertOK()
	user.PutBody(files+"c.txt", "text/plain", []byte("cccc")).AssertForbidden().
		AssertJSONPath("error.code", "limit_exceeded")
	user.PutBody(files+"a.txt", "text/plain", []byte("a2")).AssertOK()
	user.Delete(files + "b.txt").AssertNoContent()
	user.PutBody(files+"c.txt", "text/plain", []byte("cccc")).AssertOK()

	api.PatchJSON(bucket+"/docs", map[string]any{"max_objects_per_user": nil, "max_bytes_per_user": 10}).AssertOK().
		AssertJSONPath("max_objects_per_user", nil)
	user.PutBody(files+"d.txt", "text/plain", []byte("dddddd")).AssertForbidden().
		AssertJSONPath("error.code", "limit_exceeded")
	user.PutBody(files+"c.txt", "text/plain", []byte("cccccccc")).AssertOK()
	api.PutBody(files+"big.txt", "text/plain", []byte("the service role has no per-user limits")).AssertOK()
}

func TestFileSizeLimitsDefaultAndStayUnderTheInstallCeiling(t *testing.T) {
	client := platform(t, map[string]string{"TIDEPOOL_MAX_UPLOAD_BYTES": "8"})
	f := newProject(t, client)
	api := client.WithToken(f.service)
	bucket := "/api/v1/projects/" + f.project.Ref + "/buckets"
	api.PostJSON(bucket, map[string]any{"name": "tiny", "file_size_limit": 4}).AssertCreated()
	api.PostJSON(bucket, map[string]any{"name": "open", "file_size_limit": 0}).AssertCreated()
	api.PostJSON(bucket, map[string]any{"name": "bad", "file_size_limit": -1}).AssertBadRequest()
	files := "/storage/v1/" + f.project.Ref + "/object/"

	api.PutBody(files+"tiny/a.txt", "text/plain", []byte("1234")).AssertOK()
	api.PutBody(files+"tiny/b.txt", "text/plain", []byte("12345")).AssertStatus(413)
	api.PutBody(files+"open/a.txt", "text/plain", []byte("12345678")).AssertOK()
	api.PutBody(files+"open/b.txt", "text/plain", []byte("123456789")).AssertStatus(413)
}

func TestStorageHooksCanRejectUploadsAndReactToChanges(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	ctx := client.Context()
	pdb := projectDB(t, client, f)
	if _, err := pdb.CreateTable(ctx, tursodb.TableDef{Name: "audit", Columns: []tursodb.ColumnDef{{Name: "action", Type: tursodb.KindText}}}); err != nil {
		t.Fatal(err)
	}
	api.PostJSON("/api/v1/projects/"+f.project.Ref+"/buckets", map[string]any{"name": "avatars"}).AssertCreated()
	api.PostJSON("/api/v1/projects/"+f.project.Ref+"/functions", map[string]any{
		"slug": "avatar-rules",
		"http": false,
		"hooks": []map[string]string{
			{"table": "storage.avatars", "event": "before_upload"},
			{"table": "storage.*", "event": "on_upload"},
			{"table": "storage.avatars", "event": "on_delete"},
		},
		"source": `package main

import (
	"fmt"
	"strings"

	"tidepool"
)

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	if w.Phase == "before" {
		if strings.HasSuffix(w.New["name"].(string), ".exe") {
			return tidepool.Reject(422, "no programs, please")
		}
		return nil
	}
	file := w.New
	if w.Op == "delete" {
		file = w.Old
	}
	_, err := ctx.DB.Insert("audit", map[string]any{"action": fmt.Sprintf("%s %s/%s %v by %s", w.Op, file["bucket"], file["name"], file["size"], w.User.ID)})
	return err
}
`,
	}).AssertCreated().AssertJSONPath("build_error", nil)
	api.PostJSON("/api/v1/projects/"+f.project.Ref+"/functions", map[string]any{
		"slug": "wrong", "http": false, "source": "package main",
		"hooks": []map[string]string{{"table": "storage.avatars", "event": "before_insert"}},
	}).AssertBadRequest()
	api.PostJSON("/api/v1/projects/"+f.project.Ref+"/functions", map[string]any{
		"slug": "wrong", "http": false, "source": "package main",
		"hooks": []map[string]string{{"table": "posts", "event": "before_upload"}},
	}).AssertBadRequest()

	jwt, id := endUser(t, client, f, "ada@example.com")
	files := "/storage/v1/" + f.project.Ref + "/object/avatars/" + id + "/"
	client.WithToken(jwt).PutBody(files+"setup.exe", "application/octet-stream", []byte("MZ")).
		AssertUnprocessable().
		AssertJSONPath("error.message", "no programs, please")
	client.WithToken(jwt).Get(files + "setup.exe").AssertNotFound()
	client.WithToken(jwt).PutBody(files+"me.txt", "text/plain", []byte("hello")).AssertOK()
	client.WithToken(jwt).Delete(files + "me.txt").AssertNoContent()

	if rows, _, _ := pdb.Select(ctx, "audit", tursodb.Query{}); len(rows) != 0 {
		t.Fatalf("on_upload and on_delete run after the fact, got %v", rows)
	}
	if err := client.Tick("functions:on-hooks"); err != nil {
		t.Fatal(err)
	}
	rows, _, err := pdb.Select(ctx, "audit", tursodb.Query{})
	if err != nil {
		t.Fatal(err)
	}
	actions := map[any]bool{}
	for _, r := range rows {
		actions[r["action"]] = true
	}
	want := []string{"upload avatars/" + id + "/me.txt 5 by " + id, "delete avatars/" + id + "/me.txt 5 by " + id}
	if len(rows) != 2 || !actions[want[0]] || !actions[want[1]] {
		t.Fatalf("want %v, got %v", want, rows)
	}
}

func TestOverwritingSomeoneElsesFileMakesItYoursForTheLimits(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	client.WithToken(f.service).PostJSON("/api/v1/projects/"+f.project.Ref+"/buckets", map[string]any{
		"name": "shared", "read_access": "authenticated", "write_access": "authenticated", "max_bytes_per_user": 10, "max_objects_per_user": 1,
	}).AssertCreated()
	adaJWT, _ := endUser(t, client, f, "ada@example.com")
	bobJWT, bob := endUser(t, client, f, "bob@example.com")
	files := "/storage/v1/" + f.project.Ref + "/object/shared/"

	client.WithToken(adaJWT).PutBody(files+"a.txt", "text/plain", []byte("aaaa")).AssertOK()
	client.WithToken(bobJWT).PutBody(files+"b.txt", "text/plain", []byte("b")).AssertOK()
	client.WithToken(bobJWT).PutBody(files+"a.txt", "text/plain", []byte("bbbb")).AssertForbidden().
		AssertJSONPath("error.code", "limit_exceeded")
	client.WithToken(bobJWT).Delete(files + "b.txt").AssertNoContent()
	client.WithToken(bobJWT).PutBody(files+"a.txt", "text/plain", []byte("bbbbbbbbbb")).AssertOK()
	client.AssertDatabaseHas("storage_objects", db.Values{"name": "a.txt", "owner_id": bob, "size": 10})

	client.WithToken(adaJWT).PutBody(files+"c.txt", "text/plain", []byte("cccccccccc")).AssertOK()
}

func TestConcurrentUploadsToOnePathKeepItsRecordInStep(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	client.WithToken(f.service).PostJSON("/api/v1/projects/"+f.project.Ref+"/buckets", map[string]any{"name": "docs"}).AssertCreated()
	jwt, id := endUser(t, client, f, "ada@example.com")
	file := "/storage/v1/" + f.project.Ref + "/object/docs/" + id + "/a.txt"

	statuses := make([]int, 8)
	var wg sync.WaitGroup
	for i := range statuses {
		wg.Go(func() {
			statuses[i] = client.WithToken(jwt).PutBody(file, "text/plain", []byte(strings.Repeat("x", i+1))).Status
		})
	}
	wg.Wait()
	for i, status := range statuses {
		if status != 200 {
			t.Fatalf("upload %d got status %d, want 200", i, status)
		}
	}

	size := len(client.WithToken(jwt).Get(file).AssertOK().Body)
	client.AssertDatabaseCount("storage_objects", 1)
	client.AssertDatabaseHas("storage_objects", db.Values{"name": id + "/a.txt", "size": size})
}
