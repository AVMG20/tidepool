package feature_test

import (
	"strings"
	"testing"
)

func TestColumnRulesValidateRESTWrites(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref
	rest := "/rest/v1/" + f.project.Ref + "/products"

	api.PostJSON(base+"/tables", map[string]any{"name": "products", "columns": []map[string]any{
		{"name": "title", "type": "text", "rules": []string{"required", "string", "max:20"}},
		{"name": "price", "type": "real"},
	}}).AssertCreated().AssertJSONPath("columns.1.rules", []any{"required", "string", "max:20"}).AssertJSONPath("columns.2.rules", []any{})
	api.PatchJSON(base+"/tables/products/columns/price", map[string]any{"rules": []string{"nullable", "numeric", "min:0"}}).AssertOK().
		AssertJSONPath("columns.2.rules", []any{"nullable", "numeric", "min:0"}).AssertJSONPath("columns.2.type", "REAL")
	api.PatchJSON(base+"/tables/products/columns/price", map[string]any{"rules": []string{"minimum:0"}}).AssertBadRequest().
		AssertJSONPathWhere("error.message", func(msg string) bool { return len(msg) > 0 })

	api.PostJSON(rest, map[string]any{"price": -1}).
		AssertStatus(422).
		AssertJSONPath("error.code", "validation_failed").
		AssertJSONPath("error.message", "The title field is required. (and 1 more error)").
		AssertJSONPath("error.fields.title.0", "The title field is required.").
		AssertJSONPath("error.fields.price.0", "The price field must be at least 0.").
		AssertJSONMissingPath("error.row")
	api.PostJSON(rest, []map[string]any{{"title": "Lamp", "price": 10}, {"title": "A title that is far too long"}}).
		AssertStatus(422).AssertJSONPath("error.row", 1)
	api.PostJSON(rest, map[string]any{"title": "Lamp", "price": 10}).AssertCreated()
	api.PatchJSON(rest+"?title=eq.Lamp", map[string]any{"price": -5}).AssertStatus(422).AssertJSONPath("error.fields.price.0", "The price field must be at least 0.")
	api.PatchJSON(rest+"?title=eq.Lamp", map[string]any{"price": 12}).AssertOK()

	client.WithToken(f.anon).GetJSON("/rest/v1/"+f.project.Ref+"/").AssertOK().
		AssertJSONPath("components.schemas.Products.properties.title.maxLength", 20).
		AssertJSONPath("components.schemas.Products.properties.price.minimum", 0).
		AssertJSONPath("components.schemas.ProductsInsert.required", []any{"title"})

	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.service}
	m.ok("set_column_rules", map[string]any{"table": "products", "column": "title", "rules": []string{"required", "alpha"}})
	if text, failed := m.call("insert_rows", map[string]any{"table": "products", "rows": []any{map[string]any{"title": "Lamp 2"}}}); !failed || text != "Error: validation_failed: The title field must only contain letters.\nfields: {\"title\":[\"The title field must only contain letters.\"]}" {
		t.Fatalf("want a validation error, got %s", text)
	}
}

func TestMCPExplainsColumnFlagsAndRules(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.service}

	instructions := m.rpc("initialize", map[string]any{"protocolVersion": "2025-06-18"})["instructions"].(string)
	for _, want := range []string{"set_column_access", "set_column_rules", "validation_failed"} {
		if !strings.Contains(instructions, want) {
			t.Errorf("the MCP instructions should mention %s", want)
		}
	}
	tools := map[string]bool{}
	for _, tool := range m.rpc("tools/list", nil)["tools"].([]any) {
		tools[tool.(map[string]any)["name"].(string)] = true
	}
	for _, name := range []string{"set_column_access", "set_column_rules", "rotate_webhook_secret"} {
		if !tools[name] {
			t.Errorf("missing tool %s", name)
		}
	}
}
