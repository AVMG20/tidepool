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
	page := strings.Trim(r.PathValue("page"), "/")
	switch page {
	case "llms.txt":
		return LLMs(r)
	case "llms-full.txt":
		return LLMsFull(r)
	}
	base := dashboard.BaseURL(r)
	// Agents get Markdown: /docs/hooks.md, or any page with Accept: text/markdown.
	if strings.HasSuffix(page, ".md") || prefersMarkdown(r) {
		slug := page
		if slug == "" {
			slug = agentdocs.Pages[0].Slug
		}
		md, ok := agentdocs.Markdown(slug, base)
		if !ok {
			return markdown("# Not found\n\nSee " + base + "/docs/llms.txt for every page.\n").WithStatus(404)
		}
		return markdown(md)
	}

	slug := strings.ToLower(page)
	if slug == "" {
		slug = agentdocs.Pages[0].Slug
	}
	props := inertia.Props{
		"slug":  slug,
		"pages": agentdocs.Pages,
		"base":  base,
	}
	current, i, ok := agentdocs.Find(slug)
	if !ok {
		return inertia.Render("Docs/Show", props).WithStatus(404)
	}
	md, _ := agentdocs.Markdown(slug, base)
	props["page"] = current
	props["markdown"] = md
	if i > 0 {
		props["prev"] = agentdocs.Pages[i-1]
	}
	if i < len(agentdocs.Pages)-1 {
		props["next"] = agentdocs.Pages[i+1]
	}
	return inertia.Render("Docs/Show", props)
}

// LLMs serves /llms.txt and /docs/llms.txt: an index of the docs for agents.
func LLMs(r *web.Request) *web.Response {
	return markdown(agentdocs.Index(dashboard.BaseURL(r)))
}

// LLMsFull serves /llms-full.txt and /docs/llms-full.txt: every page in one file.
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
