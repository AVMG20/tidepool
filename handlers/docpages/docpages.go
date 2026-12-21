// Package docpages serves the public documentation site, and the same docs
// as plain text for agents.
package docpages

import (
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/agentdocs"
	"app/handlers/dashboard"
)

func Show(r *web.Request) *web.Response {
	page := r.PathValue("page")
	if page == "llms.txt" {
		return LLMs(r)
	}
	// Agents get Markdown: /docs/hooks.md, or any page with Accept: text/markdown.
	if strings.HasSuffix(page, ".md") || prefersMarkdown(r) {
		slug := page
		if slug == "" {
			slug = agentdocs.Pages[0].Slug
		}
		md, ok := agentdocs.Markdown(slug, dashboard.BaseURL(r))
		if !ok {
			return markdown("# Not found\n\nSee " + dashboard.BaseURL(r) + "/llms.txt for every page.\n").WithStatus(404)
		}
		return markdown(md)
	}
	return inertia.Render("Docs/Show", inertia.Props{"page": page})
}

// LLMs serves /llms.txt: an index of the docs for agents.
func LLMs(r *web.Request) *web.Response {
	return markdown(agentdocs.Index(dashboard.BaseURL(r)))
}

// LLMsFull serves /llms-full.txt: every page in one file.
func LLMsFull(r *web.Request) *web.Response {
	return markdown(agentdocs.Full(dashboard.BaseURL(r)))
}

// Skill serves /skill.md: the Tidepool Agent Skill.
func Skill(r *web.Request) *web.Response {
	return markdown(agentdocs.Skill(dashboard.BaseURL(r)))
}

func prefersMarkdown(r *web.Request) bool {
	accept := r.Header.Get("Accept")
	return strings.Contains(accept, "text/markdown") && !strings.Contains(accept, "text/html")
}

func markdown(s string) *web.Response {
	return web.Text(s).
		WithHeader("Content-Type", "text/markdown; charset=utf-8").
		WithHeader("Access-Control-Allow-Origin", "*")
}
