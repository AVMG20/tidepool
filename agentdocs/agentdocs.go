// Package agentdocs turns the documentation into plain text for agents: the
// Tidepool skill (/skill.md), an llms.txt index, every page in one file, and
// each page as raw Markdown, with this install's URL filled in.
package agentdocs

import (
	"fmt"
	"io/fs"
	"strings"

	"app/functions"
	"app/resources"
)

// Page is one documentation page.
type Page struct {
	Slug, Title, Summary string
}

// Pages lists the docs in reading order. Keep it in sync with the nav in
// resources/js/pages/Docs/Show.vue.
var Pages = []Page{
	{"getting-started", "Getting started", "Create a project, a table and your first rows."},
	{"tokens", "Tokens & scopes", "Account tokens, project keys (anon and service) and their scopes."},
	{"js-client", "JS client", "The @tidepool/js client: queries, auth, storage, functions and realtime."},
	{"rest", "REST API", "Every table as a REST endpoint: filters, ordering, paging, counts and vector search."},
	{"auth", "Auth", "End-user sign-up and sign-in, sessions and JWTs."},
	{"storage", "Storage & image transforms", "Buckets, uploads and resized webp/jpeg images."},
	{"realtime", "Realtime", "Row changes, broadcast and presence over WebSockets."},
	{"functions", "Go functions & hooks", "HTTP functions: your own endpoints written in Go."},
	{"hooks", "Table hooks", "Business rules: before, after and on hooks on every write, and read scoping."},
	{"functions-sdk", "Function SDK reference", "The tidepool package: Context, DB, Write, Reject, Fetch and allowed imports."},
	{"webhooks", "Webhooks", "Signed HTTP callbacks on row changes."},
	{"mcp", "MCP & agents", "Connect an agent over MCP and the full tool list."},
	{"backups", "Backups", "Download a project's database, and back it up and restore it."},
	{"self-hosting", "Self-hosting", "Run Tidepool on your own server."},
}

const placeholder = "https://your-tidepool.example.com"

// Markdown returns a page as Markdown with base filled in.
func Markdown(slug, base string) (string, bool) {
	slug = strings.TrimSuffix(strings.Trim(strings.ToLower(slug), "/"), ".md")
	if slug == "functions-sdk" {
		return fill(functions.Reference, base), true
	}
	if !known(slug) {
		return "", false
	}
	b, err := fs.ReadFile(resources.Docs, slug+".md")
	if err != nil {
		return "", false
	}
	return fill(string(b), base), true
}

// Skill is the Tidepool Agent Skill: the one file to point an agent at.
func Skill(base string) string {
	b, _ := fs.ReadFile(resources.Agents, "SKILL.md")
	return fill(string(b), base)
}

// Index is /llms.txt: what Tidepool is and a link to every page.
func Index(base string) string {
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }

	w("# Tidepool")
	w("")
	w("> An agent-first backend on Turso: each project is a SQLite-compatible database with a REST API per table, end-user auth, realtime, storage with image resizing, webhooks, vector search and Go functions. There is no row-level security: business rules live in Go hooks. Everything the dashboard can do is an MCP tool.")
	w("")
	w("Start with the skill, a short guide that links to everything else: %s/skill.md", base)
	w("")
	w("- MCP, one project: %s/mcp/<ref> with a project service key (`Authorization: Bearer tp_sk_...`)", base)
	w("- MCP, all projects: %s/mcp with an account token (`tp_pat_...`); it can create projects", base)
	w("- JS client: `npm install @tidepool/js`, or import %s/sdk/tidepool.js", base)
	w("- A project's own guide (URLs, keys, every table with example calls): %s/api/v1/projects/<ref>/llms.txt, or the MCP tool `get_llms_txt`", base)
	w("")
	w("## Docs")
	w("")
	for _, p := range Pages {
		w("- [%s](%s/docs/%s.md): %s", p.Title, base, p.Slug, p.Summary)
	}
	w("")
	w("## Optional")
	w("")
	w("- [Every page in one file](%s/llms-full.txt)", base)
	w("- [Tidepool skill for Claude Code](%s/skill.md): `mkdir -p ~/.claude/skills/tidepool && curl -fsSL %s/skill.md -o ~/.claude/skills/tidepool/SKILL.md`", base, base)
	return b.String()
}

// Full is /llms-full.txt: the skill and every page in one document.
func Full(base string) string {
	var b strings.Builder
	b.WriteString(Index(base))
	for _, p := range Pages {
		md, ok := Markdown(p.Slug, base)
		if !ok {
			continue
		}
		fmt.Fprintf(&b, "\n\n---\n\n<!-- %s/docs/%s.md -->\n\n%s", base, p.Slug, strings.TrimSpace(md))
	}
	b.WriteString("\n")
	return b.String()
}

func known(slug string) bool {
	for _, p := range Pages {
		if p.Slug == slug {
			return true
		}
	}
	return false
}

func fill(s, base string) string {
	s = strings.ReplaceAll(s, "{{BASE}}", base)
	return strings.ReplaceAll(s, placeholder, base)
}
