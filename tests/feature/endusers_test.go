package feature_test

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/projects"
)

func TestEndUsersSignUpAndUseTheirTokenOnREST(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	todos(t, client, f)
	auth := "/auth/v1/" + f.project.Ref
	app := client.WithToken(f.anon)

	session := app.PostJSON(auth+"/signup", map[string]any{"email": "Ada@Example.com", "password": "hunter22", "data": map[string]any{"name": "Ada"}}).
		AssertCreated().
		AssertJSONPath("token_type", "bearer").
		AssertJSONPath("expires_in", 3600).
		AssertJSONPath("user.email", "ada@example.com").
		AssertJSONPath("user.name", "Ada").
		JSON[map[string]any]()
	jwt := session["access_token"].(string)

	app.PostJSON(auth+"/signup", map[string]any{"email": "ada@example.com", "password": "hunter22"}).AssertConflict()
	app.PostJSON(auth+"/signup", map[string]any{"email": "nope", "password": "hunter22"}).AssertBadRequest()
	app.PostJSON(auth+"/signup", map[string]any{"email": "bob@example.com", "password": "123"}).AssertBadRequest()
	client.PostJSON(auth+"/signup", map[string]any{"email": "eve@example.com", "password": "hunter22"}).AssertUnauthorized()

	app.PostJSON(auth+"/token", map[string]any{"email": "ada@example.com", "password": "wrong"}).
		AssertBadRequest().AssertJSONPath("error.code", "invalid_credentials")
	signedIn := app.PostJSON(auth+"/token", map[string]any{"email": "ada@example.com", "password": "hunter22"}).
		AssertOK().JSON[map[string]any]()
	jwt = signedIn["access_token"].(string)

	user := client.WithToken(jwt)
	user.GetJSON(auth+"/user").AssertOK().AssertJSONPath("email", "ada@example.com").AssertJSONPathWhere("last_sign_in_at", func(s string) bool { return s != "" })
	app.GetJSON(auth + "/user").AssertUnauthorized()

	user.PostJSON("/rest/v1/"+f.project.Ref+"/todos", map[string]any{"title": "mine"}).AssertCreated()
	user.GetJSON("/rest/v1/"+f.project.Ref+"/todos").AssertOK().AssertJSONCount("", 1)
	user.GetJSON("/api/v1/projects/" + f.project.Ref + "/tables").AssertUnauthorized()

	other := newProject(t, client)
	user.GetJSON("/rest/v1/" + other.project.Ref + "/todos").AssertUnauthorized()
}

func TestAdminsManageEndUsers(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref + "/users"

	id := api.PostJSON(base, map[string]any{"email": "ada@example.com", "password": "hunter22"}).AssertCreated().JSON[map[string]any]()["id"].(string)
	api.GetJSON(base).AssertOK().AssertJSONCount("", 1).AssertJSONPath("0.id", id)
	client.WithToken(f.anon).GetJSON(base).AssertForbidden()

	client.ActingAs(&f.user).Get("/project/"+f.project.Ref+"/auth").AssertOK().AssertInertia("Project/Auth").AssertProp("users", 1).AssertProp("users_table", "users")
	api.GetJSON("/api/v1/projects/"+f.project.Ref).AssertOK().AssertJSONPath("stats.users", 1)

	api.DeleteJSON(base + "/" + id).AssertNoContent()
	api.DeleteJSON(base + "/" + id).AssertNotFound()
	api.GetJSON(base).AssertOK().AssertJSONCount("", 0)
}

func TestEndUserSignInsAreThrottled(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	login := "/auth/v1/" + f.project.Ref + "/token"
	anon := client.WithToken(f.anon)

	for range 30 {
		anon.PostJSON(login, map[string]any{"email": "nobody@example.com", "password": "wrong-password"}).AssertBadRequest()
	}
	anon.PostJSON(login, map[string]any{"email": "nobody@example.com", "password": "wrong-password"}).AssertStatus(429)
}

// sessionsDB opens the project database to inspect or age sessions.
func sessionsDB(t *testing.T, client *laraveltest.Client, f fixture) *sql.DB {
	t.Helper()
	pdb, err := projects.DB(client.Context(), &f.project)
	if err != nil {
		t.Fatal(err)
	}
	return pdb.SQL
}

func signIn(t *testing.T, app *laraveltest.Client, f fixture, email string) map[string]any {
	t.Helper()
	return app.PostJSON("/auth/v1/"+f.project.Ref+"/token", map[string]any{"email": email, "password": "hunter22"}).
		AssertOK().JSON[map[string]any]()
}

func TestEndUsersStaySignedInWithRefreshTokens(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	auth := "/auth/v1/" + f.project.Ref
	app := client.WithToken(f.anon)
	refresh := func(token string) *webtest.Response {
		return app.PostJSON(auth+"/token?grant_type=refresh_token", map[string]any{"refresh_token": token})
	}

	signedUp := app.PostJSON(auth+"/signup", map[string]any{"email": "ada@example.com", "password": "hunter22"}).AssertCreated().JSON[map[string]any]()
	if signedUp["refresh_token"] == "" || signedUp["expires_at"] == nil {
		t.Fatalf("signup should start a session, got %v", signedUp)
	}

	first := signIn(t, app, f, "ada@example.com")
	t0 := first["refresh_token"].(string)

	second := refresh(t0).AssertOK().AssertJSONPath("token_type", "bearer").AssertJSONPath("expires_in", 3600).AssertJSONPath("user.email", "ada@example.com").JSON[map[string]any]()
	t1 := second["refresh_token"].(string)
	if t1 == t0 {
		t.Fatal("a refresh should rotate the refresh token")
	}
	client.WithToken(second["access_token"].(string)).GetJSON(auth+"/user").AssertOK().AssertJSONPath("email", "ada@example.com")

	// A tab that raced with the refresh gets the session's current token.
	refresh(t0).AssertOK().AssertJSONPath("refresh_token", t1)

	// Refreshing slides the session's expiry to 30 days from now.
	pdb := sessionsDB(t, client, f)
	var expires string
	if err := pdb.QueryRow(`SELECT expires_at FROM _tp_sessions WHERE token_hash <> '' ORDER BY last_used_at DESC LIMIT 1`).Scan(&expires); err != nil {
		t.Fatal(err)
	}
	if at, _ := time.Parse("2006-01-02T15:04:05.000Z", expires); time.Until(at) < 29*24*time.Hour {
		t.Fatalf("the session should last 30 more days, expires %s", expires)
	}

	// Replaying the old token after the grace window revokes the session.
	if _, err := pdb.Exec(`UPDATE _tp_sessions SET rotated_at = '2000-01-01T00:00:00.000Z'`); err != nil {
		t.Fatal(err)
	}
	refresh(t0).AssertBadRequest().AssertJSONPath("error.code", "invalid_grant")
	refresh(t1).AssertBadRequest().AssertJSONPath("error.code", "invalid_grant")

	// Forged or foreign tokens are refused without touching any session.
	third := signIn(t, app, f, "ada@example.com")
	refresh("not-a-token").AssertBadRequest().AssertJSONPath("error.code", "invalid_grant")
	other := newProject(t, client)
	client.WithToken(other.anon).PostJSON("/auth/v1/"+other.project.Ref+"/token?grant_type=refresh_token", map[string]any{"refresh_token": third["refresh_token"]}).
		AssertBadRequest()
	refresh(third["refresh_token"].(string)).AssertOK()
	app.PostJSON(auth+"/token?grant_type=refresh_token", map[string]any{}).AssertBadRequest().AssertJSONPath("error.code", "invalid_grant")
	app.PostJSON(auth+"/token?grant_type=magic", map[string]any{}).AssertBadRequest().AssertJSONPath("error.code", "unsupported_grant_type")
}

func TestUnusedSessionsExpireAfterThirtyDays(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	app := client.WithToken(f.anon)
	app.PostJSON("/auth/v1/"+f.project.Ref+"/signup", map[string]any{"email": "ada@example.com", "password": "hunter22"}).AssertCreated()
	token := signIn(t, app, f, "ada@example.com")["refresh_token"]

	if _, err := sessionsDB(t, client, f).Exec(`UPDATE _tp_sessions SET expires_at = ?`, time.Now().Add(-time.Minute).UTC().Format("2006-01-02T15:04:05.000Z")); err != nil {
		t.Fatal(err)
	}
	app.PostJSON("/auth/v1/"+f.project.Ref+"/token?grant_type=refresh_token", map[string]any{"refresh_token": token}).
		AssertBadRequest().AssertJSONPath("error.code", "invalid_grant").
		AssertJSONPathWhere("error.message", func(s string) bool { return strings.Contains(s, "30 days") })
}

func TestEndUsersSignOut(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	auth := "/auth/v1/" + f.project.Ref
	app := client.WithToken(f.anon)
	refresh := func(token any) *webtest.Response {
		return app.PostJSON(auth+"/token?grant_type=refresh_token", map[string]any{"refresh_token": token})
	}
	app.PostJSON(auth+"/signup", map[string]any{"email": "ada@example.com", "password": "hunter22"}).AssertCreated()

	phone, laptop, tablet := signIn(t, app, f, "ada@example.com"), signIn(t, app, f, "ada@example.com"), signIn(t, app, f, "ada@example.com")

	client.WithToken(phone["access_token"].(string)).Post(auth+"/logout", nil).AssertNoContent()
	refresh(phone["refresh_token"]).AssertBadRequest()
	refresh(laptop["refresh_token"]).AssertOK()

	// With an expired access token, the refresh token signs out instead.
	app.PostJSON(auth+"/logout", map[string]any{"refresh_token": tablet["refresh_token"]}).AssertNoContent()
	refresh(tablet["refresh_token"]).AssertBadRequest()
	app.PostJSON(auth+"/logout", map[string]any{}).AssertUnauthorized()

	desk, couch := signIn(t, app, f, "ada@example.com"), signIn(t, app, f, "ada@example.com")
	client.WithToken(desk["access_token"].(string)).Post(auth+"/logout?scope=others", nil).AssertNoContent()
	refresh(couch["refresh_token"]).AssertBadRequest()
	desk = refresh(desk["refresh_token"]).AssertOK().JSON[map[string]any]()
	client.WithToken(desk["access_token"].(string)).Post(auth+"/logout?scope=global", nil).AssertNoContent()
	refresh(desk["refresh_token"]).AssertBadRequest()
}

func TestAdminsSignUsersOutEverywhere(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	app := client.WithToken(f.anon)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref + "/users"
	refresh := func(token any) *webtest.Response {
		return app.PostJSON("/auth/v1/"+f.project.Ref+"/token?grant_type=refresh_token", map[string]any{"refresh_token": token})
	}

	id := api.PostJSON(base, map[string]any{"email": "ada@example.com", "password": "hunter22"}).AssertCreated().JSON[map[string]any]()["id"].(string)
	a, b := signIn(t, app, f, "ada@example.com"), signIn(t, app, f, "ada@example.com")
	api.GetJSON("/rest/v1/"+f.project.Ref+"/_tp_sessions?user_id=eq."+id).AssertOK().AssertJSONCount("", 2)
	api.DeleteJSON(base+"/"+id+"/sessions").AssertOK().AssertJSONPath("revoked", 2)
	refresh(a["refresh_token"]).AssertBadRequest()
	refresh(b["refresh_token"]).AssertBadRequest()
	api.DeleteJSON(base + "/nope/sessions").AssertNotFound()
	app.DeleteJSON(base + "/" + id + "/sessions").AssertForbidden()

	c := signIn(t, app, f, "ada@example.com")
	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.service}
	if got := m.ok("sign_out_user", map[string]any{"email": "ada@example.com"}).(map[string]any); got["revoked"] != 1.0 {
		t.Fatalf("want 1 session revoked, got %v", got)
	}
	refresh(c["refresh_token"]).AssertBadRequest()

	d := signIn(t, app, f, "ada@example.com")
	api.DeleteJSON(base + "/" + id).AssertNoContent()
	refresh(d["refresh_token"]).AssertBadRequest()
	var left int
	if err := sessionsDB(t, client, f).QueryRow(`SELECT COUNT(*) FROM _tp_sessions`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("deleting a user should end their sessions, %d left (%v)", left, err)
	}
}

func TestChangingThePasswordEndsOtherSessions(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	auth := "/auth/v1/" + f.project.Ref
	app := client.WithToken(f.anon)
	app.PostJSON(auth+"/signup", map[string]any{"email": "ada@example.com", "password": "hunter22"}).AssertCreated()
	here, elsewhere := signIn(t, app, f, "ada@example.com"), signIn(t, app, f, "ada@example.com")
	user := client.WithToken(here["access_token"].(string))

	user.PutJSON(auth+"/user", map[string]any{"password": "correct horse", "current_password": "wrong"}).
		AssertBadRequest().AssertJSONPath("error.code", "invalid_credentials")
	user.PutJSON(auth+"/user", map[string]any{"password": "123", "current_password": "hunter22"}).AssertBadRequest()
	app.PutJSON(auth+"/user", map[string]any{"password": "correct horse", "current_password": "hunter22"}).AssertUnauthorized()

	fresh := user.PutJSON(auth+"/user", map[string]any{"password": "correct horse", "current_password": "hunter22"}).
		AssertOK().JSON[map[string]any]()
	for _, old := range []any{here["refresh_token"], elsewhere["refresh_token"]} {
		app.PostJSON(auth+"/token?grant_type=refresh_token", map[string]any{"refresh_token": old}).AssertBadRequest()
	}
	app.PostJSON(auth+"/token?grant_type=refresh_token", map[string]any{"refresh_token": fresh["refresh_token"]}).AssertOK()
	app.PostJSON(auth+"/token", map[string]any{"email": "ada@example.com", "password": "correct horse"}).AssertOK()
}

func TestSessionRefreshesAreThrottled(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	anon := client.WithToken(f.anon)
	for range 30 {
		anon.PostJSON("/auth/v1/"+f.project.Ref+"/token?grant_type=refresh_token", map[string]any{"refresh_token": "x"}).AssertBadRequest()
	}
	anon.PostJSON("/auth/v1/"+f.project.Ref+"/token?grant_type=refresh_token", map[string]any{"refresh_token": "x"}).AssertStatus(429)
}
