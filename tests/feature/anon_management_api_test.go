package feature_test

import (
	"strings"
	"testing"

	"app/models"
	"app/projects"
)

func TestAnonKeysCannotManageBucketsEvenWithDataWrite(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	_, anon, err := projects.CreateToken(client.Context(), &f.project, projects.NewToken{
		Name: "browser", Role: models.RoleAnon, Scopes: []string{models.ScopeDataRead, models.ScopeDataWrite},
	})
	if err != nil {
		t.Fatal(err)
	}
	buckets := "/api/v1/projects/" + f.project.Ref + "/buckets"
	client.WithToken(f.service).PostJSON(buckets, map[string]any{"name": "private"}).AssertCreated()

	browser := client.WithToken(anon)
	browser.PostJSON(buckets, map[string]any{"name": "mine"}).AssertForbidden()
	browser.PatchJSON(buckets+"/private", map[string]any{"read_access": "public"}).AssertForbidden()
	browser.DeleteJSON(buckets + "/private").AssertForbidden()

	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: anon}
	for tool, args := range map[string]map[string]any{
		"create_bucket": {"name": "mine"},
		"update_bucket": {"name": "private", "read_access": "public"},
		"delete_bucket": {"name": "private"},
	} {
		if text, failed := m.call(tool, args); !failed || !strings.Contains(text, "service") {
			t.Fatalf("%s with an anon key: %s", tool, text)
		}
	}

	client.WithToken(f.service).GetJSON(buckets).AssertOK().AssertJSONCount("", 1).AssertJSONPath("0.read_access", "owner")
}

func TestAnonKeysDoNotSeeHiddenColumnsInTheSchema(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	base := "/api/v1/projects/" + f.project.Ref
	client.WithToken(f.service).PostJSON(base+"/tables", map[string]any{"name": "posts", "columns": []map[string]any{
		{"name": "title", "type": "text"},
		{"name": "spam_score", "type": "real", "hidden": true, "default": 0.5},
	}}).AssertCreated()

	hasSpamScore := func(table map[string]any) bool {
		for _, c := range table["columns"].([]any) {
			if c.(map[string]any)["name"] == "spam_score" {
				return true
			}
		}
		return false
	}
	if !hasSpamScore(client.WithToken(f.service).GetJSON(base + "/tables/posts").AssertOK().JSON[map[string]any]()) {
		t.Fatal("the service role sees hidden columns")
	}

	anon := client.WithToken(f.anon)
	if hasSpamScore(anon.GetJSON(base + "/tables/posts").AssertOK().JSON[map[string]any]()) {
		t.Fatal("an anon key saw a hidden column in /tables/posts")
	}
	for _, table := range anon.GetJSON(base + "/tables").AssertOK().JSON[[]map[string]any]() {
		if table["name"] == "posts" && hasSpamScore(table) {
			t.Fatal("an anon key saw a hidden column in /tables")
		}
	}
	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.anon}
	if described := m.ok("describe_table", map[string]any{"table": "posts"}).(map[string]any); hasSpamScore(described) || strings.Contains(described["sql"].(string), "spam_score") {
		t.Fatalf("describe_table showed an anon key a hidden column: %v", described)
	}
}

func TestAnonKeysDoNotSeeProjectStats(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	url := "/api/v1/projects/" + f.project.Ref

	client.WithToken(f.service).GetJSON(url).AssertOK().AssertJSONPath("stats.users", 0)
	client.WithToken(f.anon).GetJSON(url).AssertOK().AssertJSONPath("project.ref", f.project.Ref).AssertJSONMissingPath("stats")
}
