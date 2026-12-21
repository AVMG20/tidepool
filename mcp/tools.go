package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strings"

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
	tools = append(tools, savedQueryTools...)
	tools = append(tools, backupTools...)
	tools = append(tools, oauthTools...)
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
	return argError("", json.Unmarshal(b, v))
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
	return argError(name, json.Unmarshal(b, v))
}

// argError turns a JSON decoding error into one that names the argument
// and the type it needs, e.g. `columns[2].unique must be a boolean, not a
// string`.
func argError(name string, err error) error {
	if err == nil || errors.Is(err, tursodb.ErrInvalid) {
		return err
	}
	var typ *json.UnmarshalTypeError
	if !errors.As(err, &typ) {
		return fmt.Errorf("invalid arguments: %v", err)
	}
	path := typ.Field
	if name != "" {
		path = strings.TrimSuffix(name+"."+path, ".")
	}
	path = indexPath.ReplaceAllString(path, "[$1]")
	if path == "" {
		path = "the arguments"
	}
	return fmt.Errorf("%s must be %s, not %s", path, jsonType(typ.Type), article(typ.Value))
}

var indexPath = regexp.MustCompile(`\.(\d+)`)

func jsonType(t reflect.Type) string {
	switch t.Kind() {
	case reflect.Pointer:
		return jsonType(t.Elem())
	case reflect.String:
		return "a string"
	case reflect.Bool:
		return "a boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "an integer"
	case reflect.Float32, reflect.Float64:
		return "a number"
	case reflect.Slice, reflect.Array:
		return "an array"
	case reflect.Map, reflect.Struct:
		return "an object"
	}
	return "a " + t.String()
}

// article names the JSON value decoding got ("string", "bool", "number 1.5").
func article(value string) string {
	kind, literal, _ := strings.Cut(value, " ")
	switch kind {
	case "":
		return "that"
	case "bool":
		return "a boolean"
	case "array", "object":
		return "an " + kind
	case "number":
		if literal != "" {
			return "the number " + literal
		}
	}
	return "a " + kind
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
