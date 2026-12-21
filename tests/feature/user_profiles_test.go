package feature_test

import (
	"testing"

	"go.laravel.com/laraveltest"

	"app/endusers"
	"app/tursodb"
)

func TestProjectsGetAUsersTableWithLockedSystemColumns(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref

	api.GetJSON(base+"/tables/users").AssertOK().
		AssertJSONPath("columns.0.name", "id").
		AssertJSONPath("columns.0.system", true).
		AssertJSONPath("columns.0.owner", true).
		AssertJSONPath("columns.1.name", "email").
		AssertJSONPath("columns.1.system", true).
		AssertJSONPath("columns.2.name", "name").
		AssertJSONPath("columns.2.system", false).
		AssertJSONPath("columns.3.name", "avatar_url").
		AssertJSONPath("columns.6.name", "email_confirmed_at")

	api.DeleteJSON(base + "/tables/users").AssertBadRequest()
	api.PatchJSON(base+"/tables/users", map[string]any{"name": "people"}).AssertBadRequest()
	api.DeleteJSON(base + "/tables/users/columns/email").AssertBadRequest()
	api.PatchJSON(base+"/tables/users/columns/email", map[string]any{"name": "mail"}).AssertBadRequest()
	api.PatchJSON(base+"/tables/users/columns/email", map[string]any{"type": "integer"}).AssertBadRequest()
	api.PatchJSON(base+"/tables/users/columns/id", map[string]any{"owner": false}).AssertBadRequest()
	api.PatchJSON(base+"/tables/users/columns/created_at", map[string]any{"read_only": false}).AssertBadRequest()
	api.PostJSON(base+"/tables/users/columns", map[string]any{"name": "password_hash", "type": "text"}).AssertBadRequest()
	api.PatchJSON(base+"/tables/users/columns/last_sign_in_at", map[string]any{"hidden": true}).AssertOK()

	// Its other columns are the user's to change.
	api.PatchJSON(base+"/tables/users/columns/avatar_url", map[string]any{"name": "picture"}).AssertOK()
	api.DeleteJSON(base + "/tables/users/columns/picture").AssertOK()
	api.PostJSON(base+"/tables/users/columns", map[string]any{"name": "plan", "type": "text", "default": "free"}).AssertCreated()

	// Rows come and go with end users only.
	rest := client.WithToken(f.service)
	rest.PostJSON("/rest/v1/"+f.project.Ref+"/users", map[string]any{"id": "x", "email": "x@example.com"}).AssertForbidden()
	rest.PostJSON("/rest/v1/"+f.project.Ref+"/users", map[string]any{"name": "Nobody"}).AssertForbidden()
}

// profileProject is a project whose users table has a read-only role, a
// hidden note and a column with a rule, and whose service key reaches REST.
func profileProject(t *testing.T) (*laraveltest.Client, fixture, func(string) map[string]any) {
	t.Helper()
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	columns := "/api/v1/projects/" + f.project.Ref + "/tables/users/columns"
	api.PostJSON(columns, map[string]any{"name": "role", "type": "text", "default": "member", "read_only": true}).AssertCreated()
	api.PostJSON(columns, map[string]any{"name": "notes", "type": "text", "hidden": true}).AssertCreated()
	api.PostJSON(columns, map[string]any{"name": "username", "type": "text", "unique": true, "rules": []string{"alpha_dash", "max:20"}}).AssertCreated()

	signUp := func(email string) map[string]any {
		return client.WithToken(f.anon).PostJSON("/auth/v1/"+f.project.Ref+"/signup", map[string]any{"email": email, "password": "hunter22", "data": map[string]any{"name": email}}).
			AssertCreated().JSON[map[string]any]()
	}
	return client, f, signUp
}

func TestSignUpFillsTheProfileAndGetUserReturnsIt(t *testing.T) {
	client, f, _ := profileProject(t)
	auth := "/auth/v1/" + f.project.Ref
	anon := client.WithToken(f.anon)

	session := anon.PostJSON(auth+"/signup", map[string]any{"email": "ada@example.com", "password": "hunter22", "data": map[string]any{"name": "Ada", "username": "ada"}}).
		AssertCreated().
		AssertJSONPath("user.name", "Ada").
		AssertJSONPath("user.username", "ada").
		AssertJSONPath("user.role", "member").
		AssertJSONPath("user.has_password", true).
		AssertJSONMissingPath("user.notes").
		JSON[map[string]any]()
	id := session["user"].(map[string]any)["id"].(string)

	// Unknown, read-only, system and invalid fields are refused, not dropped.
	anon.PostJSON(auth+"/signup", map[string]any{"email": "eve@example.com", "password": "hunter22", "data": map[string]any{"nickname": "eve"}}).AssertBadRequest()
	anon.PostJSON(auth+"/signup", map[string]any{"email": "eve@example.com", "password": "hunter22", "data": map[string]any{"role": "admin"}}).
		AssertBadRequest().AssertJSONPath("error.code", "read_only_column")
	anon.PostJSON(auth+"/signup", map[string]any{"email": "eve@example.com", "password": "hunter22", "data": map[string]any{"email": "x@example.com"}}).
		AssertBadRequest().AssertJSONPath("error.code", "read_only_column")
	anon.PostJSON(auth+"/signup", map[string]any{"email": "eve@example.com", "password": "hunter22", "data": map[string]any{"username": "not valid!"}}).
		AssertUnprocessable().AssertJSONPath("error.code", "validation_failed")
	anon.PostJSON(auth+"/signup", map[string]any{"email": "eve@example.com", "password": "hunter22", "data": map[string]any{"username": "ada"}}).AssertConflict()
	if _, err := endusers.FindByEmail(client.Context(), projectDB(t, client, f), "eve@example.com"); err == nil {
		t.Fatal("a refused sign-up left its user behind")
	}

	user := client.WithToken(session["access_token"].(string))
	user.GetJSON(auth+"/user").AssertOK().
		AssertJSONPath("id", id).
		AssertJSONPath("email", "ada@example.com").
		AssertJSONPath("name", "Ada").
		AssertJSONPath("role", "member").
		AssertJSONMissingPath("notes")

	client.WithToken(f.service).GetJSON("/rest/v1/"+f.project.Ref+"/users?id=eq."+id).AssertOK().
		AssertJSONPath("0.name", "Ada").AssertJSONPath("0.email", "ada@example.com").AssertJSONPath("0.notes", nil)
}

func TestEndUsersUpdateOnlyTheirOwnWritableProfileFields(t *testing.T) {
	client, f, signUp := profileProject(t)
	auth := "/auth/v1/" + f.project.Ref
	rest := "/rest/v1/" + f.project.Ref + "/users"
	ada, bob := signUp("ada@example.com"), signUp("bob@example.com")
	adaID, bobID := ada["user"].(map[string]any)["id"].(string), bob["user"].(map[string]any)["id"].(string)
	user := client.WithToken(ada["access_token"].(string))

	user.PutJSON(auth+"/user", map[string]any{"data": map[string]any{"name": "Ada Lovelace"}}).AssertOK().
		AssertJSONPath("name", "Ada Lovelace").AssertJSONMissingPath("access_token")
	user.PutJSON(auth+"/user", map[string]any{"data": map[string]any{"role": "admin"}}).AssertBadRequest().AssertJSONPath("error.code", "read_only_column")
	user.PutJSON(auth+"/user", map[string]any{"data": map[string]any{"email": "eve@example.com"}}).AssertBadRequest()
	user.PutJSON(auth+"/user", map[string]any{"data": map[string]any{"nickname": "x"}}).AssertBadRequest()

	// Over REST they see and change their own row only.
	user.GetJSON(rest).AssertOK().AssertJSONCount("", 1).AssertJSONPath("0.id", adaID).AssertJSONMissingPath("0.notes")
	user.PatchJSON(rest+"?id=eq."+bobID, map[string]any{"name": "Hacked"}).AssertOK().AssertJSONCount("", 0)
	user.PatchJSON(rest+"?id=eq."+adaID, map[string]any{"role": "admin"}).AssertBadRequest().AssertJSONPath("error.code", "read_only_column")
	user.PatchJSON(rest+"?id=eq."+adaID, map[string]any{"id": bobID}).AssertBadRequest()
	user.DeleteJSON(rest + "?id=eq." + adaID).AssertForbidden()
	client.WithToken(f.anon).GetJSON(rest).AssertOK().AssertJSONCount("", 0)

	// The service role sets read-only and hidden fields, never system ones.
	service := client.WithToken(f.service)
	service.PatchJSON(rest+"?id=eq."+bobID, map[string]any{"role": "admin", "notes": "VIP"}).AssertOK().AssertJSONPath("0.role", "admin")
	service.PatchJSON(rest+"?id=eq."+bobID, map[string]any{"email": "x@example.com"}).AssertBadRequest().AssertJSONPath("error.code", "read_only_column")
	service.DeleteJSON(rest + "?id=eq." + bobID).AssertForbidden()
	client.WithToken(bob["access_token"].(string)).GetJSON(auth+"/user").AssertOK().AssertJSONPath("role", "admin").AssertJSONMissingPath("notes")
	service.GetJSON("/api/v1/projects/"+f.project.Ref+"/users").AssertOK().AssertJSONPathWhere("", func(users []any) bool {
		for _, u := range users {
			if u.(map[string]any)["notes"] == "VIP" {
				return true
			}
		}
		return false
	})

	// Admins create users with read-only fields set.
	service.PostJSON("/api/v1/projects/"+f.project.Ref+"/users", map[string]any{"email": "cy@example.com", "password": "hunter22", "data": map[string]any{"role": "editor"}}).
		AssertCreated().AssertJSONPath("role", "editor")
}

func TestDeletingAUserDeletesTheirProfileRow(t *testing.T) {
	client, f, signUp := profileProject(t)
	id := signUp("ada@example.com")["user"].(map[string]any)["id"].(string)
	service := client.WithToken(f.service)
	service.GetJSON("/rest/v1/"+f.project.Ref+"/users").AssertOK().AssertJSONCount("", 1)

	service.DeleteJSON("/api/v1/projects/" + f.project.Ref + "/users/" + id).AssertNoContent()
	service.GetJSON("/rest/v1/"+f.project.Ref+"/users").AssertOK().AssertJSONCount("", 0)
}

func TestSignUpRunsTheUsersTableHooks(t *testing.T) {
	client, f, _ := profileProject(t)
	client.WithToken(f.service).PostJSON("/api/v1/projects/"+f.project.Ref+"/functions", map[string]any{"slug": "new-users", "http": false, "hooks": []map[string]string{{"table": "users", "event": "before_insert"}}, "source": `package main

import (
	"strings"

	"tidepool"
)

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	if ctx.User.Role != "auth" {
		return tidepool.Reject(403, "only sign-ups add users")
	}
	email, _ := w.New["email"].(string)
	if strings.HasSuffix(email, "@blocked.example.com") {
		return tidepool.Reject(403, "sign-ups from blocked.example.com are closed")
	}
	if w.New["name"] == nil {
		w.New["name"] = strings.Split(email, "@")[0]
	}
	return nil
}
`}).AssertCreated().AssertJSONPath("build_error", nil)

	anon := client.WithToken(f.anon)
	auth := "/auth/v1/" + f.project.Ref
	anon.PostJSON(auth+"/signup", map[string]any{"email": "grace@example.com", "password": "hunter22"}).AssertCreated().AssertJSONPath("user.name", "grace")
	anon.PostJSON(auth+"/signup", map[string]any{"email": "eve@blocked.example.com", "password": "hunter22"}).AssertForbidden()
	anon.PostJSON(auth+"/token", map[string]any{"email": "eve@blocked.example.com", "password": "hunter22"}).AssertBadRequest()
}

func TestExistingUsersGetProfileRowsFromTheirData(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ctx := client.Context()
	db := projectDB(t, client, f)

	// A project from before the users table: users with data, no table.
	if _, err := db.Run(ctx, `DROP TABLE users`, nil, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL.ExecContext(ctx, `INSERT INTO _tp_users (id, email, password_hash, data, created_at) VALUES
		('u-1', 'ada@example.com', '', '{"name":"Ada","avatar_url":"https://example.com/ada.png","plan":"pro"}', '2026-01-01T00:00:00Z'),
		('u-2', 'bob@example.com', '', '{}', '2026-01-02T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}

	if err := endusers.EnsureProfiles(ctx, db); err != nil {
		t.Fatal(err)
	}
	rows, _, err := db.Select(ctx, tursodb.UsersTable, tursodb.Query{Order: []tursodb.Order{{Column: "email"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0]["name"] != "Ada" || rows[0]["avatar_url"] != "https://example.com/ada.png" || rows[1]["name"] != nil {
		t.Fatalf("existing users were not backfilled from their data: %v", rows)
	}
	ada, err := endusers.Find(ctx, db, "u-1")
	if err != nil || ada.Profile["name"] != "Ada" || string(ada.Data) != `{"name":"Ada","avatar_url":"https://example.com/ada.png","plan":"pro"}` {
		t.Fatalf("the profile should be read from the table and data kept: %+v, %v", ada, err)
	}
}

func TestAProjectsOwnUsersTableIsLeftAlone(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ctx := client.Context()
	db := projectDB(t, client, f)
	for _, stmt := range []string{`DROP TABLE users`, `CREATE TABLE users (id INTEGER PRIMARY KEY, handle TEXT)`} {
		if _, err := db.Run(ctx, stmt, nil, "test"); err != nil {
			t.Fatal(err)
		}
	}

	client.WithToken(f.anon).PostJSON("/auth/v1/"+f.project.Ref+"/signup", map[string]any{"email": "ada@example.com", "password": "hunter22", "data": map[string]any{"plan": "free"}}).
		AssertCreated().AssertJSONPath("user.data.plan", "free")
	client.WithToken(f.service).DeleteJSON("/api/v1/projects/" + f.project.Ref + "/tables/users").AssertNoContent()
}

func TestTheTableEditorsCommonProfileFieldsFitAUsersTableWithRows(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	auth := "/auth/v1/" + f.project.Ref
	session := client.WithToken(f.anon).PostJSON(auth+"/signup", map[string]any{"email": "ada@example.com", "password": "hunter22"}).
		AssertCreated().JSON[map[string]any]()

	columns := "/api/v1/projects/" + f.project.Ref + "/tables/users/columns"
	for _, field := range []map[string]any{
		{"name": "first_name", "type": "text", "rules": []string{"nullable", "string", "max:100"}},
		{"name": "last_name", "type": "text", "rules": []string{"nullable", "string", "max:100"}},
		{"name": "username", "type": "text", "unique": true, "rules": []string{"nullable", "alpha_dash", "min:3", "max:30"}},
		{"name": "phone", "type": "text", "rules": []string{"nullable", "string", "max:30"}},
		{"name": "bio", "type": "text", "rules": []string{"nullable", "string", "max:1000"}},
		{"name": "locale", "type": "text", "rules": []string{"nullable", "string", "max:20"}},
		{"name": "role", "type": "text", "not_null": true, "default": "member", "read_only": true},
	} {
		api.PostJSON(columns, field).AssertCreated()
	}

	user := client.WithToken(session["access_token"].(string))
	user.GetJSON(auth+"/user").AssertOK().AssertJSONPath("role", "member").AssertJSONPath("username", nil)
	user.PutJSON(auth+"/user", map[string]any{"data": map[string]any{"first_name": "Ada", "username": "ada"}}).AssertOK().
		AssertJSONPath("first_name", "Ada").AssertJSONPath("username", "ada")
	user.PutJSON(auth+"/user", map[string]any{"data": map[string]any{"role": "admin"}}).AssertBadRequest()
}

func TestAWrongCurrentPasswordLeavesTheProfileUnchanged(t *testing.T) {
	client, f, signUp := profileProject(t)
	auth := "/auth/v1/" + f.project.Ref
	user := client.WithToken(signUp("ada@example.com")["access_token"].(string))

	user.PutJSON(auth+"/user", map[string]any{"data": map[string]any{"name": "Mallory"}, "password": "new-password", "current_password": "wrong"}).
		AssertBadRequest().AssertJSONPath("error.code", "invalid_credentials")
	user.PutJSON(auth+"/user", map[string]any{"data": map[string]any{"name": "Mallory"}, "password": "short"}).AssertBadRequest()
	user.GetJSON(auth+"/user").AssertOK().AssertJSONPath("name", "ada@example.com")
}
