package feature_test

import (
	"net/url"
	"os"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/projects"
	"app/services"
)

func TestUsersCanCreateAProject(t *testing.T) {
	client := platform(t)
	user := client.Create(factories.User)

	res := client.ActingAs(&user).WithoutRedirects().Post("/projects", url.Values{"name": {"Tide"}})

	project := onlyProject(t, client, user)
	res.AssertRedirect("/project/" + project.Ref)
	if _, err := os.Stat(services.From(client.Context()).Turso.Path(project.Ref)); err != nil {
		t.Fatalf("the project database was not created: %v", err)
	}
	client.AssertDatabaseHas("tokens", db.Values{"project_id": project.ID, "role": models.RoleAnon})
	client.AssertDatabaseHas("tokens", db.Values{"project_id": project.ID, "role": models.RoleService})

	page := client.ActingAs(&user).Get("/project/"+project.Ref).AssertOK().
		AssertInertia("Project/Overview").
		AssertProp("project.ref", project.Ref).
		AssertProp("stats.tables", 1)
	serviceKey := page.Prop[string]("flash.token")
	anonKey := page.Prop[string]("project.anon_key")

	client.WithToken(serviceKey).GetJSON("/api/v1/projects/"+project.Ref+"/tables").AssertOK().AssertJSONCount("", 1).AssertJSONPath("0.name", "users")
	client.WithToken(anonKey).PostJSON("/api/v1/projects/"+project.Ref+"/tables", map[string]any{"name": "posts"}).AssertForbidden()
}

func TestProjectNamesAreRequired(t *testing.T) {
	client := platform(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).From("/projects").Post("/projects", url.Values{"name": {""}}).AssertInvalid("name")
}

func TestTheProjectsPageListsProjectsWithUsage(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)

	client.ActingAs(&f.user).Get("/projects").AssertOK().
		AssertInertia("Projects/Index").
		AssertPropCount("projects", 1).
		AssertProp("projects.0.ref", f.project.Ref).
		AssertProp("projects.0.tables", 1).
		AssertProp("usage.projects", 1).
		AssertProp("usage.quota_bytes", 5<<30)
}

func TestUsersCannotCreateMoreProjectsThanAllowed(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	limit := int64(1)
	f.user.MaxProjects = &limit
	if err := model.Save(client.Context(), &f.user); err != nil {
		t.Fatal(err)
	}

	client.ActingAs(&f.user).From("/projects").Post("/projects", url.Values{"name": {"Second"}}).AssertInvalid("name")

	pat := accountToken(t, client, f.user, models.ScopeProjectsCreate)
	client.WithToken(pat).PostJSON("/api/v1/projects", map[string]any{"name": "Second"}).
		AssertForbidden().
		AssertJSONPath("error.code", "quota_exceeded")
}

func TestProjectPagesAreOnlyForTheirOwner(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	other := client.Create(factories.User)

	client.ActingAs(&other).Get("/project/" + f.project.Ref).AssertNotFound()
	client.ActingAs(&f.user).Get("/project/"+f.project.Ref+"/sql").AssertOK().AssertInertia("Project/SqlEditor").AssertPropCount("queries", 0)
	client.ActingAs(&f.user).Get("/project/"+f.project.Ref+"/api-keys").AssertOK().AssertInertia("Project/ApiKeys").AssertPropCount("tokens", 2)
	client.ActingAs(&f.user).Get("/project/" + f.project.Ref + "/editor/missing").AssertNotFound()
}

func TestAccountTokensCanBeCreatedAndRevoked(t *testing.T) {
	client := platform(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).WithoutRedirects().Post("/account/tokens", url.Values{"name": {"Agent"}, "scopes[]": {models.ScopeProjectsRead}}).
		AssertRedirect("/account/tokens")
	page := client.ActingAs(&user).Get("/account/tokens").AssertOK().
		AssertInertia("Account/Tokens").
		AssertPropCount("tokens", 1).
		AssertProp("tokens.0.scopes", []string{models.ScopeProjectsRead})
	secret := page.Prop[string]("flash.token")

	client.WithToken(secret).GetJSON("/api/v1/projects").AssertOK().AssertJSONCount("", 0)
	client.WithToken(secret).PostJSON("/api/v1/projects", map[string]any{"name": "Nope"}).AssertForbidden()

	id := page.Prop[int64]("tokens.0.id")
	client.ActingAs(&user).Delete("/account/tokens/" + itoa(id)).AssertRedirect("/account/tokens")
	client.WithToken(secret).GetJSON("/api/v1/projects").AssertUnauthorized()
}

func TestTheManagementAPIManagesProjects(t *testing.T) {
	client := platform(t)
	user := client.Create(factories.User)
	pat := accountToken(t, client, user)

	client.GetJSON("/api/v1/projects").AssertUnauthorized().AssertJSONPath("error.code", "unauthorized")

	created := client.WithToken(pat).PostJSON("/api/v1/projects", map[string]any{"name": "Agentic"}).AssertCreated()
	ref := created.JSON[map[string]any]()["project"].(map[string]any)["ref"].(string)
	service := created.JSON[map[string]any]()["service_key"].(string)

	client.WithToken(pat).GetJSON("/api/v1/projects").AssertOK().AssertJSONCount("", 1).AssertJSONPath("0.ref", ref)
	client.WithToken(pat).GetJSON("/api/v1/projects/"+ref).AssertOK().
		AssertJSONPath("project.name", "Agentic").
		AssertJSONPath("stats.tables", 1)
	client.WithToken(pat).PatchJSON("/api/v1/projects/"+ref, map[string]any{"name": "Renamed"}).AssertOK().AssertJSONPath("name", "Renamed")

	client.WithToken(service).PatchJSON("/api/v1/projects/"+ref, map[string]any{"name": "Nope"}).AssertForbidden()
	client.WithToken(service).DeleteJSON("/api/v1/projects/" + ref).AssertForbidden()
	client.WithToken(service).PostJSON("/api/v1/projects/"+ref+"/tokens", map[string]any{"name": "x"}).AssertForbidden()

	client.WithToken(pat).DeleteJSON("/api/v1/projects/" + ref).AssertNoContent()
	client.AssertDatabaseMissing("projects", db.Values{"ref": ref})
	client.AssertDatabaseMissing("tokens", db.Values{"name": "service", "user_id": user.ID})
	if _, err := os.Stat(services.From(client.Context()).Turso.Path(ref)); !os.IsNotExist(err) {
		t.Fatal("deleting a project should remove its database")
	}
}

func TestProjectTokensAreManagedThroughTheAPI(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	pat := accountToken(t, client, f.user)
	base := "/api/v1/projects/" + f.project.Ref + "/tokens"

	res := client.WithToken(pat).PostJSON(base, map[string]any{"name": "reader", "role": "service", "scopes": []string{"data:read"}}).AssertCreated()
	secret := res.JSON[map[string]any]()["secret"].(string)
	id := int64(res.JSON[map[string]any]()["token"].(map[string]any)["id"].(float64))

	client.WithToken(secret).GetJSON("/api/v1/projects/" + f.project.Ref + "/tables").AssertOK()
	client.WithToken(secret).PostJSON("/api/v1/projects/"+f.project.Ref+"/sql", map[string]any{"query": "select 1"}).AssertForbidden()
	client.WithToken(pat).PostJSON(base, map[string]any{"name": "bad", "scopes": []string{"everything"}}).AssertBadRequest()

	client.WithToken(pat).GetJSON(base).AssertOK().AssertJSONCount("", 3)
	client.WithToken(pat).DeleteJSON(base + "/" + itoa(id)).AssertNoContent()
	client.WithToken(secret).GetJSON("/api/v1/projects/" + f.project.Ref + "/tables").AssertUnauthorized()
}

func TestAProjectTokenCannotTouchAnotherProject(t *testing.T) {
	client := platform(t)
	a := newProject(t, client)
	b := newProject(t, client)

	client.WithToken(a.service).GetJSON("/api/v1/projects/" + b.project.Ref + "/tables").AssertUnauthorized()
	client.WithToken(a.service).GetJSON("/rest/v1/" + b.project.Ref + "/anything").AssertUnauthorized()
	client.WithToken(accountToken(t, client, a.user)).GetJSON("/api/v1/projects/" + b.project.Ref).AssertUnauthorized()
}

func onlyProject(t *testing.T, client *laraveltest.Client, user models.User) models.Project {
	t.Helper()
	list, err := projects.List(client.Context(), &user)
	if err != nil || len(list) != 1 {
		t.Fatalf("want one project, got %v (%v)", list, err)
	}
	return list[0]
}

func accountToken(t *testing.T, client *laraveltest.Client, user models.User, scopes ...string) string {
	t.Helper()
	_, secret, err := projects.CreateAccountToken(client.Context(), &user, projects.NewToken{Name: "test", Scopes: scopes})
	if err != nil {
		t.Fatal(err)
	}
	return secret
}

func TestAnonKeysCannotHoldDangerousScopes(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	pat := accountToken(t, client, f.user)
	base := "/api/v1/projects/" + f.project.Ref + "/tokens"

	for _, scope := range []string{models.ScopeSQL, models.ScopeSchemaWrite, models.ScopeAuthAdmin, models.ScopeFunctions, models.ScopeWebhooks} {
		client.WithToken(pat).PostJSON(base, map[string]any{"name": "public", "role": "anon", "scopes": []string{models.ScopeDataRead, scope}}).
			AssertStatus(422).
			AssertJSONPath("error.code", "invalid_scope").
			AssertJSONPathWhere("error.message", func(s string) bool { return strings.Contains(s, scope) && strings.Contains(s, "service key") })
	}
	client.WithToken(pat).PostJSON(base, map[string]any{"name": "public", "role": "anon", "scopes": []string{models.ScopeDataRead, models.ScopeDataWrite, models.ScopeRealtime}}).
		AssertCreated()

	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: pat}
	if text, failed := m.call("create_token", map[string]any{"name": "public", "role": "anon", "scopes": []string{models.ScopeSQL}}); !failed || !strings.Contains(text, "service key") {
		t.Fatalf("MCP should refuse sql on an anon key, got %s", text)
	}

	// An anon key that got a dangerous scope before this rule existed loses it.
	_, secret, err := projects.CreateToken(client.Context(), &f.project, projects.NewToken{Name: "old", Role: models.RoleAnon})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(client.Context(), `UPDATE tokens SET scopes = '["data:read","sql"]' WHERE name = 'old'`); err != nil {
		t.Fatal(err)
	}
	client.WithToken(secret).PostJSON("/api/v1/projects/"+f.project.Ref+"/sql", map[string]any{"query": "select 1"}).AssertForbidden()
}
