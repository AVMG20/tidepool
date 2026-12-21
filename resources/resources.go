package resources

import (
	"embed"
	"io/fs"
)

//go:embed views
var files embed.FS

var Views, _ = fs.Sub(files, "views")

//go:embed docs/*.md agents/*.md
var docs embed.FS

// Docs holds the documentation pages (Markdown), served raw to agents at
// /docs/{page}.md and bundled into /llms-full.txt.
var Docs, _ = fs.Sub(docs, "docs")

// Agents holds the agent entry points: the Tidepool skill.
var Agents, _ = fs.Sub(docs, "agents")
