package feature_test

import (
	"strings"
	"testing"
)

func TestAgentsCanReadTheDocsAsMarkdown(t *testing.T) {
	client := platform(t)

	skill := client.Get("/skill.md").AssertOK().AssertHeader("Content-Type", "text/markdown; charset=utf-8").Body
	for _, want := range []string{"name: tidepool", "/docs/js-client.md", "/docs/hooks.md", "/mcp/<ref>", "before_select"} {
		if !strings.Contains(skill, want) {
			t.Errorf("skill.md is missing %q", want)
		}
	}
	if strings.Contains(skill, "{{BASE}}") {
		t.Error("skill.md still has the {{BASE}} placeholder")
	}

	index := client.Get("/llms.txt").AssertOK().Body
	for _, want := range []string{"# Tidepool", "/skill.md", "/docs/getting-started.md", "/docs/functions-sdk.md", "/llms-full.txt"} {
		if !strings.Contains(index, want) {
			t.Errorf("llms.txt is missing %q", want)
		}
	}
	if client.Get("/docs/llms.txt").AssertOK().Body != index {
		t.Error("/docs/llms.txt should serve the same index")
	}

	hooks := client.Get("/docs/hooks.md").AssertOK().Body
	if !strings.HasPrefix(hooks, "# Table hooks") || strings.Contains(hooks, "your-tidepool.example.com") {
		t.Fatalf("hooks.md should be raw Markdown with this install's URL: %.200s", hooks)
	}
	if !strings.Contains(client.Get("/docs/functions-sdk.md").AssertOK().Body, "tidepool.Reject") {
		t.Error("functions-sdk.md should be the SDK reference")
	}
	if !strings.HasPrefix(client.WithHeader("Accept", "text/markdown").Get("/docs/js-client").AssertOK().Body, "# JS client") {
		t.Error("Accept: text/markdown should get the page as Markdown")
	}
	client.Get("/docs/nope.md").AssertNotFound()
	client.Get("/docs/../../go.mod.md").AssertNotFound()

	full := client.Get("/llms-full.txt").AssertOK().Body
	for _, want := range []string{"# JS client", "# Table hooks", "# Tidepool functions SDK"} {
		if !strings.Contains(full, want) {
			t.Errorf("llms-full.txt is missing %q", want)
		}
	}
}

func TestDocsSiteServesAgentsTheSamePages(t *testing.T) {
	client := platform(t)

	index := client.Get("/docs/llms.txt").AssertOK().AssertHeader("Content-Type", "text/markdown; charset=utf-8").Body
	for _, want := range []string{"## Functions & jobs", "/docs/jobs.md", "/docs/secrets.md", "/docs/logs.md", "/docs/oauth.md", "/docs/llms-full.txt"} {
		if !strings.Contains(index, want) {
			t.Errorf("/docs/llms.txt is missing %q", want)
		}
	}

	full := client.Get("/docs/llms-full.txt").AssertOK().AssertHeader("Content-Type", "text/markdown; charset=utf-8").Body
	for _, want := range []string{"# Jobs & schedules", "# Environment & encryption", "# Logs & health", "# OAuth sign-in", "# Tidepool functions SDK"} {
		if !strings.Contains(full, want) {
			t.Errorf("/docs/llms-full.txt is missing %q", want)
		}
	}
	if full != client.Get("/llms-full.txt").AssertOK().Body {
		t.Error("/docs/llms-full.txt and /llms-full.txt should be the same file")
	}

	jobs := client.Get("/docs/jobs.md").AssertOK().Body
	if !strings.HasPrefix(jobs, "# Jobs & schedules") || !strings.Contains(jobs, "ctx.Queue") {
		t.Errorf("jobs.md should be the raw page: %.200s", jobs)
	}

	client.Get("/docs/jobs").AssertOK().AssertInertia("Docs/Show").
		AssertProp("slug", "jobs").
		AssertProp("page.title", "Jobs & schedules").
		AssertProp("prev.slug", "hooks").
		AssertProp("next.slug", "secrets")
	client.Get("/docs").AssertOK().AssertInertia("Docs/Show").AssertProp("page.slug", "getting-started")
	client.Get("/docs/nope").AssertNotFound().AssertInertia("Docs/Show").AssertProp("slug", "nope")
}

func TestMCPServesDocsPages(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.service}

	if text := m.ok("get_docs", map[string]any{"page": "js-client"}).(string); !strings.Contains(text, "createClient") {
		t.Fatalf("get_docs js-client: %.200s", text)
	}
	if text, failed := m.call("get_docs", map[string]any{"page": "nope"}); !failed || !strings.Contains(text, "js-client") {
		t.Fatalf("an unknown page should fail and list the pages: %s", text)
	}

	llms := client.WithToken(f.anon).Get("/api/v1/projects/" + f.project.Ref + "/llms.txt").AssertOK().Body
	for _, want := range []string{"## JavaScript client", "createClient('", f.project.Ref, "/skill.md"} {
		if !strings.Contains(llms, want) {
			t.Errorf("project llms.txt is missing %q", want)
		}
	}
}
