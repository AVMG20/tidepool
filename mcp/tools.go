package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"

	"app/access"
	"app/models"
	"app/services"
	"app/tursodb"
)

type object = map[string]any

// tool is one MCP tool. Project tools run on call.project; account tools
// (only on /mcp) have none.
type tool struct {
	name        string
	description string
	params      object
	required    []string
	scope       string
	account     bool
	run         func(c *call) (any, error)
}

type call struct {
	ctx       context.Context
	principal *access.Principal
	project   *models.Project
	args      map[string]any
}

var tools []tool

func init() {
	tools = append(tools, accountTools...)
	tools = append(tools, schemaTools...)
	tools = append(tools, rowTools...)
	tools = append(tools, functionTools...)
	tools = append(tools, webhookTools...)
	tools = append(tools, platformTools...)
}

func (c *call) db() (*tursodb.DB, error) {
	return services.From(c.ctx).Turso.Open(c.ctx, c.project.Ref)
}

func (c *call) actor() tursodb.Actor {
	return c.principal.Actor("mcp")
}

func (c *call) str(name string) (string, error) {
	v, ok := c.args[name]
	if !ok || v == nil {
		return "", fmt.Errorf("missing required argument %q", name)
	}
	s, ok := v.(string)
	if !ok || s == "" {
		return "", fmt.Errorf("argument %q must be a non-empty string", name)
	}
	return s, nil
}

func (c *call) optStr(name string) string {
	s, _ := c.args[name].(string)
	return s
}

func (c *call) int(name string, fallback int) (int, error) {
	v, ok := c.args[name]
	if !ok || v == nil {
		return fallback, nil
	}
	f, ok := v.(float64)
	if !ok || f != math.Trunc(f) {
		return 0, fmt.Errorf("argument %q must be an integer", name)
	}
	return int(f), nil
}

func (c *call) id(name string) (int64, error) {
	if _, ok := c.args[name]; !ok {
		return 0, fmt.Errorf("missing required argument %q", name)
	}
	n, err := c.int(name, 0)
	return int64(n), err
}

// decode copies the arguments into v through JSON, so tool arguments can
// fill the same structs the REST API takes.
func (c *call) decode(v any) error {
	b, err := json.Marshal(c.args)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("invalid arguments: %v", err)
	}
	return nil
}

// arg decodes one argument into v.
func (c *call) arg(name string, v any) error {
	raw, ok := c.args[name]
	if !ok || raw == nil {
		return fmt.Errorf("missing required argument %q", name)
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("argument %q: %v", name, err)
	}
	return nil
}

func str(description string) object {
	return object{"type": "string", "description": description}
}

func integer(description string) object {
	return object{"type": "integer", "description": description}
}

func boolean(description string) object {
	return object{"type": "boolean", "description": description}
}

func stringList(description string) object {
	return object{"type": "array", "items": object{"type": "string"}, "description": description}
}

func anyObject(description string) object {
	return object{"type": "object", "description": description, "additionalProperties": true}
}
