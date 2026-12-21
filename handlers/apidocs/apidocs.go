// Package apidocs serves a project's generated API description: OpenAPI as
// JSON or YAML, and llms.txt.
package apidocs

import (
	"encoding/json"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/openapi"
)

func JSON(r *web.Request) *web.Response {
	doc, err := openapi.Document(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}
	body, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return web.Fail(err)
	}

	return web.Text(string(body)).WithHeader("Content-Type", "application/json")
}

func YAML(r *web.Request) *web.Response {
	doc, err := openapi.Document(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}
	body, err := openapi.YAML(doc)
	if err != nil {
		return web.Fail(err)
	}

	return web.Text(string(body)).WithHeader("Content-Type", "application/yaml")
}

func LLMs(r *web.Request) *web.Response {
	text, err := openapi.LLMs(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}

	return web.Text(text).WithHeader("Content-Type", "text/markdown; charset=utf-8")
}
