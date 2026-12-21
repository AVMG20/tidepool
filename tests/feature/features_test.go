package feature_test

import (
	"strings"
	"testing"

	"app/models"
)

func TestNewProjectsShowOnlyTheBasics(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)

	page := client.ActingAs(&f.user).Get("/project/"+f.project.Ref).AssertOK().
		AssertPropCount("project.features", 8)
	for i := range 8 {
		page.AssertProp("project.features."+itoa(int64(i))+".visible", false)
	}
}

func TestFeaturesCanBeSwitchedOnAndOff(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	pat := accountToken(t, client, f.user)
	url := "/api/v1/projects/" + f.project.Ref + "/features"

	client.WithToken(pat).PatchJSON(url, map[string]any{"realtime": true, "mcp": true}).AssertOK().
		AssertJSONPath("3.key", "realtime").
		AssertJSONPath("3.enabled", true).
		AssertJSONPath("3.visible", true).
		AssertJSONPath("7.visible", true).
		AssertJSONPath("1.visible", false)

	client.WithToken(pat).PatchJSON(url, map[string]any{"mcp": false}).AssertOK()
	client.ActingAs(&f.user).Get("/project/"+f.project.Ref+"/settings").AssertOK().
		AssertProp("project.features.3.visible", true).
		AssertProp("project.features.7.visible", false)

	client.WithToken(pat).PatchJSON(url, map[string]any{"billing": true}).AssertStatus(400).AssertJSONPath("error.code", "bad_request")
	client.WithToken(f.service).PatchJSON(url, map[string]any{"storage": true}).AssertForbidden()
	client.WithToken(f.service).GetJSON(url).AssertOK().AssertJSONCount("", 8)
}

func TestFeaturesInUseAreShown(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)

	client.WithToken(f.service).PostJSON("/api/v1/projects/"+f.project.Ref+"/buckets", map[string]any{"name": "docs"}).AssertCreated()
	client.WithToken(f.anon).PostJSON("/auth/v1/"+f.project.Ref+"/signup", map[string]any{"email": "ada@example.com", "password": "hunter22"}).AssertCreated()

	client.ActingAs(&f.user).Get("/project/"+f.project.Ref).AssertOK().
		AssertProp("project.features.0.key", "auth").
		AssertProp("project.features.0.in_use", true).
		AssertProp("project.features.0.visible", true).
		AssertProp("project.features.1.key", "storage").
		AssertProp("project.features.1.enabled", false).
		AssertProp("project.features.1.visible", true).
		AssertProp("project.features.2.visible", false)
}

func TestHiddenFeaturePagesStillOpen(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)

	client.ActingAs(&f.user).Get("/project/"+f.project.Ref+"/storage").AssertOK().
		AssertInertia("Project/Storage").
		AssertProp("project.features.1.visible", false)
}

func TestAgentsCanSetFeatures(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)

	account := &mcpClient{t: t, client: client, path: "/mcp", token: accountToken(t, client, f.user, models.ScopeProjectsRead)}
	states := account.ok("set_project_features", map[string]any{"project": f.project.Ref, "storage": true}).([]any)
	if s := states[1].(map[string]any); s["key"] != "storage" || s["enabled"] != true {
		t.Fatalf("storage was not switched on: %v", s)
	}

	project := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.service}
	if text, failed := project.call("set_project_features", map[string]any{"storage": false}); !failed || !strings.Contains(text, "account token") {
		t.Errorf("a project key changed features: %s", text)
	}
	if text, failed := account.call("set_project_features", map[string]any{"project": f.project.Ref, "storage": "yes"}); !failed || !strings.Contains(text, "storage must be a boolean") {
		t.Errorf("unexpected error %s", text)
	}
}
