package feature_test

import (
	"testing"
)

func TestEndUsersSignUpAndUseTheirTokenOnREST(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	todos(t, client, f)
	auth := "/auth/v1/" + f.project.Ref
	app := client.WithToken(f.anon)

	session := app.PostJSON(auth+"/signup", map[string]any{"email": "Ada@Example.com", "password": "hunter22", "data": map[string]any{"plan": "free"}}).
		AssertCreated().
		AssertJSONPath("token_type", "bearer").
		AssertJSONPath("expires_in", 3600).
		AssertJSONPath("user.email", "ada@example.com").
		AssertJSONPath("user.data.plan", "free").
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

	client.ActingAs(&f.user).Get("/project/"+f.project.Ref+"/auth").AssertOK().AssertInertia("Project/Auth").AssertPropCount("users", 1)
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
