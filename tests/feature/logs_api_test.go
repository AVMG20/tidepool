package feature_test

import (
	"testing"
)

const flakyEndpoint = `package main

import "tidepool"

func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {
	if req.Path == "/fail" {
		return nil, tidepool.Reject(503, "upstream is down")
	}
	return "ok", nil
}
`

func TestProjectLogsShowWhatRanAndWhatFailed(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	base := "/api/v1/projects/" + f.project.Ref
	api := client.WithToken(f.service)

	api.PostJSON(base+"/functions", map[string]any{"slug": "flaky", "public": true, "source": flakyEndpoint}).AssertCreated()
	client.GetJSON("/functions/v1/" + f.project.Ref + "/flaky").AssertOK()
	client.GetJSON("/functions/v1/" + f.project.Ref + "/flaky/fail").AssertStatus(503)
	client.WithToken(f.anon).GetJSON("/rest/v1/" + f.project.Ref + "/missing").AssertNotFound()
	client.GetJSON("/rest/v1/" + f.project.Ref + "/missing").AssertUnauthorized()

	client.GetJSON(base + "/logs").AssertUnauthorized()
	client.WithToken(f.anon).GetJSON(base + "/logs").AssertForbidden()
	api.GetJSON(base + "/logs?source=nope").AssertBadRequest()

	all := api.GetJSON(base + "/logs").AssertOK().JSON[[]map[string]any]()
	counts := map[string]int{}
	for _, e := range all {
		counts[e["source"].(string)+"/"+e["level"].(string)]++
	}
	if counts["api/error"] != 3 || counts["function/ok"] != 1 || counts["function/error"] != 1 {
		t.Fatalf("want 3 failed API requests (one is the failing function) and one ok and one failed function run, got %v", counts)
	}

	api.GetJSON(base+"/logs?source=api").AssertOK().AssertJSONCount("", 3).AssertJSONPath("0.status", 401).AssertJSONPath("0.trigger", "rest")
	api.GetJSON(base+"/logs?source=function&level=error").AssertOK().AssertJSONCount("", 1).
		AssertJSONPath("0.function", "flaky").AssertJSONPath("0.status", 503).AssertJSONPath("0.link", "/project/"+f.project.Ref+"/functions/flaky")
	api.GetJSON(base+"/logs?level=ok").AssertOK().AssertJSONCount("", 1)

	first := api.GetJSON(base+"/logs?limit=2").AssertOK().AssertJSONCount("", 2).JSON[[]map[string]any]()
	rest := api.GetJSON(base + "/logs?before=" + first[1]["id"].(string)).AssertOK().JSON[[]map[string]any]()
	if len(rest) != len(all)-2 || rest[0]["id"] != all[2]["id"] {
		t.Fatalf("the next page should continue after %v, got %v", first[1]["id"], rest)
	}

	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.service}
	errors := m.ok("get_project_logs", map[string]any{"level": "error", "source": "function"}).([]any)
	if len(errors) != 1 || errors[0].(map[string]any)["detail"] == "" {
		t.Fatalf("unexpected MCP logs %v", errors)
	}
	if text, failed := m.call("get_project_logs", map[string]any{"level": "warn"}); !failed || len(text) == 0 {
		t.Fatalf("an unknown level should be refused, got %s", text)
	}
}

func TestLogsPageAndOverviewHealthRender(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	client.WithToken(f.anon).GetJSON("/rest/v1/" + f.project.Ref + "/missing").AssertNotFound()
	page := client.ActingAs(&f.user)

	page.Get("/project/"+f.project.Ref+"/logs?level=error").AssertOK().AssertInertia("Project/Logs").
		AssertPropCount("entries", 1).AssertProp("level", "error").AssertProp("entries.0.source", "api")
	page.Get("/project/"+f.project.Ref+"/logs?source=bogus").AssertOK().AssertProp("source", "")
	page.Get("/project/"+f.project.Ref).AssertOK().AssertInertia("Project/Overview").
		AssertProp("health.api.error", 1).AssertProp("health.pending_jobs", 0)
	page.Get("/project/"+f.project.Ref+"/settings").AssertOK().AssertInertia("Project/Settings").AssertPropCount("secrets", 0)
}
