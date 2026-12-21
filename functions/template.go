package functions

import _ "embed"

// Reference is the SDK reference in Markdown, shown beside the editor and
// served to agents.
//
//go:embed reference.md
var Reference string

// Template is the source of a new HTTP function.
const Template = `package main

import (
	"strings"

	"tidepool"
)

// Handle answers requests to /functions/v1/{ref}/{slug}.
func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {
	var input struct {
		Name string ` + "`json:\"name\"`" + `
	}
	if req.Method == "POST" {
		if err := req.JSON(&input); err != nil {
			return nil, err
		}
	}
	if input.Name == "" {
		input.Name = req.Query["name"]
	}
	if strings.TrimSpace(input.Name) == "" {
		input.Name = "world"
	}

	ctx.Log("greeting", input.Name, "as", ctx.User.Role)
	return map[string]any{"message": "Hello, " + input.Name + "!"}, nil
}
`

// HookTemplate is the source of a new hook-only function.
const HookTemplate = `package main

import (
	"strings"

	"tidepool"
)

// Hook runs for the writes in the function's hooks. Return an error to
// reject the write; in before hooks, changes to w.New are saved.
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	if w.Op == "delete" {
		return nil
	}
	if title, ok := w.New["title"].(string); ok {
		if strings.TrimSpace(title) == "" {
			return tidepool.Reject(422, "title cannot be empty")
		}
		w.New["title"] = strings.TrimSpace(title)
	}
	return nil
}
`
