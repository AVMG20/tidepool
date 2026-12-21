package feature_test

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"app/openapi"
	"app/tursodb"
)

func TestOpenAPIDescribesTheLiveSchema(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	pdb := blogTables(t, client, f)
	if _, err := pdb.AddColumn(client.Context(), "posts", tursodb.ColumnDef{Name: "embedding", Type: tursodb.KindVector, Dimensions: 3}); err != nil {
		t.Fatal(err)
	}
	api := client.WithToken(f.service)
	api.PostJSON("/api/v1/projects/"+f.project.Ref+"/functions", map[string]any{"slug": "hello", "public": true}).AssertCreated()
	base := "/api/v1/projects/" + f.project.Ref
	rest := "/rest/v1/" + f.project.Ref

	client.GetJSON(base + "/openapi.json").AssertUnauthorized()
	api.GetJSON(base+"/openapi.json").AssertOK().
		AssertJSONPath("openapi", "3.1.0").
		AssertJSONPath("info.title", "Demo API").
		AssertJSONPath("paths."+rest+"/posts.get.operationId", "list_posts")

	doc, err := openapi.Document(client.Context(), &f.project)
	if err != nil {
		t.Fatal(err)
	}
	paths := doc["paths"].(map[string]any)
	for _, p := range []string{rest + "/posts", rest + "/comments", rest + "/posts/nearest", "/auth/v1/" + f.project.Ref + "/token", "/storage/v1/" + f.project.Ref + "/render/{bucket}/{path}", "/functions/v1/" + f.project.Ref + "/hello"} {
		if paths[p] == nil {
			t.Errorf("missing path %s", p)
		}
	}
	if paths[rest+"/comments/nearest"] != nil {
		t.Error("only tables with vectors get a nearest path")
	}
	posts := doc["components"].(map[string]any)["schemas"].(map[string]any)["Posts"].(map[string]any)["properties"].(map[string]any)
	if posts["embedding"].(map[string]any)["maxItems"] != 3 || posts["id"].(map[string]any)["type"] != "integer" {
		t.Fatalf("unexpected posts schema %v", posts)
	}

	body := api.Get(base+"/openapi.yaml").AssertOK().AssertHeader("Content-Type", "application/yaml").Body
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(body), &parsed); err != nil || parsed["openapi"] != "3.1.0" {
		t.Fatalf("invalid YAML: %v", err)
	}

	llms := client.WithToken(f.anon).Get(base + "/llms.txt").AssertOK().Body
	for _, want := range []string{"# Demo", "### posts", "| embedding | vector(3) |", "/realtime/v1/" + f.project.Ref, "`hello`", "## Function SDK reference"} {
		if !strings.Contains(llms, want) {
			t.Errorf("llms.txt is missing %q", want)
		}
	}
}
