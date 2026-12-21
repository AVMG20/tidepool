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
	Slug    string `json:"slug"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Group   string `json:"group"`
}

// Pages lists the docs in reading order, which is also the order of the
// docs site's sidebar and its previous/next links.
var Pages = []Page{
	{"getting-started", "Getting started", "Create a project, a table and your first rows.", "Getting started"},
	{"tokens", "Tokens & scopes", "Account tokens, project keys (anon and service) and their scopes.", "Getting started"},
	{"js-client", "JS client", "The JavaScript client: queries, auth, storage, functions and realtime.", "Getting started"},
	{"rest", "REST API", "Every table as a REST endpoint: filters, ordering, paging, counts and vector search.", "Database"},
	{"backups", "Backups", "Download a project's database, and back it up and restore it.", "Database"},
	{"auth", "Users & sessions", "End-user sign-up and sign-in, sessions and JWTs.", "Auth"},
	{"oauth", "OAuth sign-in", "Sign users in with Discord, Google, GitHub or your own OAuth provider.", "Auth"},
	{"functions", "Go functions", "HTTP functions: your own endpoints written in Go.", "Functions & jobs"},
	{"hooks", "Table hooks", "Business rules: before, after and on hooks on every write, and read scoping.", "Functions & jobs"},
	{"jobs", "Jobs & schedules", "A durable job queue with retries, and cron schedules that queue jobs.", "Functions & jobs"},
	{"secrets", "Environment & encryption", "Project environment variables, encrypting stored values, hashing and tokens.", "Functions & jobs"},
	{"functions-sdk", "Function SDK reference", "The tidepool package: Context, DB, Write, Job, Reject, Fetch and allowed imports.", "Functions & jobs"},
	{"realtime", "Realtime", "Row changes, broadcast and presence over WebSockets.", "Realtime & storage"},
	{"storage", "Storage & image transforms", "Buckets, uploads and resized webp/jpeg images.", "Realtime & storage"},
	{"webhooks", "Webhooks", "Signed HTTP callbacks on row changes.", "Realtime & storage"},
	{"mcp", "MCP & agents", "Connect an agent over MCP and the full tool list.", "Agents"},
	{"logs", "Logs & health", "The project's activity log and health summary: failed requests, functions, jobs and webhooks.", "Operate"},
	{"self-hosting", "Self-hosting", "Run Tidepool on your own server.", "Operate"},
}

// Find returns the page with the given slug.
func Find(slug string) (Page, int, bool) {
	for i, p := range Pages {
		if p.Slug == slug {
			return p, i, true
		}
	}
	return Page{}, -1, false
}

const placeholder = "https://your-tidepool.example.com"

// Markdown returns a page as Markdown with base filled in.
func Markdown(slug, base string) (string, bool) {
	slug = strings.TrimSuffix(strings.Trim(strings.ToLower(slug), "/"), ".md")
	if slug == "functions-sdk" {
		return fill(functions.Reference, base), true
	}
	if _, _, ok := Find(slug); !ok {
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
	w("- JS client: download or import %s/sdk/tidepool.js (types in tidepool.d.ts beside it)", base)
	w("- A project's own guide (URLs, keys, every table with example calls): %s/api/v1/projects/<ref>/llms.txt, or the MCP tool `get_llms_txt`", base)
	w("")
	group := ""
	for _, p := range Pages {
		if p.Group != group {
			if group != "" {
				w("")
			}
			group = p.Group
			w("## %s", group)
			w("")
		}
		w("- [%s](%s/docs/%s.md): %s", p.Title, base, p.Slug, p.Summary)
	}
	w("")
	w("## Optional")
	w("")
	w("- [Every page in one file](%s/docs/llms-full.txt)", base)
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

func fill(s, base string) string {
	s = strings.ReplaceAll(s, "{{BASE}}", base)
	return strings.ReplaceAll(s, placeholder, base)
}
