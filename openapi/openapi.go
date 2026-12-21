// Package openapi describes a project's live API: an OpenAPI 3.1 document
// generated from its schema and functions, and llms.txt for agents.
package openapi

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/config"
	"gopkg.in/yaml.v3"

	"app/functions"
	"app/models"
	"app/services"
	"app/tursodb"
)

type object = map[string]any

// Document returns the OpenAPI 3.1 document of a project's REST, auth,
// storage and HTTP function endpoints.
func Document(ctx context.Context, project *models.Project) (map[string]any, error) {
	tables, fns, err := load(ctx, project)
	if err != nil {
		return nil, err
	}

	base := BaseURL(ctx)
	paths := object{}
	schemas := object{
		"Error": object{
			"type": "object",
			"properties": object{"error": object{
				"type": "object",
				"properties": object{
					"code":    object{"type": "string", "description": "e.g. validation_failed, read_only_column, rejected (by a hook), foreign_key_violation, not_found, forbidden."},
					"message": object{"type": "string"},
					"fields":  object{"type": "object", "description": "validation_failed: the messages per column.", "additionalProperties": object{"type": "array", "items": object{"type": "string"}}},
					"row":     object{"type": "integer", "description": "validation_failed in a bulk insert: the index of the failing row."},
				},
				"required": []string{"code", "message"},
			}},
		},
		"User": object{
			"type": "object",
			"properties": object{
				"id": object{"type": "string"}, "email": object{"type": "string", "format": "email"},
				"data": object{"type": "object"}, "created_at": object{"type": "string", "format": "date-time"},
			},
		},
		"Session": object{
			"type": "object",
			"properties": object{
				"access_token": object{"type": "string", "description": "A JWT for Authorization: Bearer, valid for expires_in seconds (one hour)."},
				"token_type":   object{"type": "string", "const": "bearer"},
				"expires_in":   object{"type": "integer"}, "expires_at": object{"type": "integer", "description": "Unix time in seconds when access_token expires."},
				"refresh_token": object{"type": "string", "description": "Exchange at /token?grant_type=refresh_token for the next access token. Single use: each refresh returns a new one. The session ends after 30 days without a refresh."},
				"user":          ref("User"),
			},
		},
	}

	for _, t := range tables {
		t = clientView(t)
		schemas[schemaName(t.Name)] = rowSchema(t, false)
		if t.Type == "table" {
			schemas[schemaName(t.Name)+"Insert"] = rowSchema(t, true)
		}
		restPaths(paths, project.Ref, t)
	}
	authPaths(paths, project.Ref)
	storagePaths(paths, project.Ref)
	for _, fn := range fns {
		if fn.HTTP && fn.Enabled {
			paths["/functions/v1/"+project.Ref+"/"+fn.Slug] = functionPath(fn)
		}
	}

	return object{
		"openapi": "3.1.0",
		"info": object{
			"title":       project.Name + " API",
			"version":     "1.0.0",
			"description": "Tidepool project " + project.Ref + ". Send a project key or a user's JWT as `Authorization: Bearer <key>` (or an `apikey` header). Generated from the live schema.",
		},
		"servers":  []object{{"url": base}},
		"security": []object{{"bearer": []string{}}, {"apikey": []string{}}},
		"components": object{
			"securitySchemes": object{
				"bearer": object{"type": "http", "scheme": "bearer", "description": "A project key (tp_anon_..., tp_sk_...), an account token or an end user's JWT."},
				"apikey": object{"type": "apiKey", "in": "header", "name": "apikey"},
			},
			"schemas": schemas,
			"responses": object{
				"Error": object{"description": "An error.", "content": jsonContent(ref("Error"))},
			},
		},
		"paths": paths,
	}, nil
}

// YAML encodes a document as YAML.
func YAML(doc map[string]any) ([]byte, error) {
	return yaml.Marshal(doc)
}

// BaseURL is the public origin of this Tidepool install.
func BaseURL(ctx context.Context) string {
	return strings.TrimRight(config.From(ctx).App.URL, "/")
}

func load(ctx context.Context, project *models.Project) ([]tursodb.Table, []models.Function, error) {
	db, err := services.From(ctx).Turso.Open(ctx, project.Ref)
	if err != nil {
		return nil, nil, err
	}
	tables, err := db.Tables(ctx)
	if err != nil {
		return nil, nil, err
	}
	fns, err := functions.List(ctx, project)
	if err != nil {
		return nil, nil, err
	}
	return tables, fns, nil
}

func restPaths(paths object, projectRef string, t tursodb.Table) {
	name := schemaName(t.Name)
	params := []any{
		query("select", "Comma-separated columns to return, e.g. `id,title`.", object{"type": "string"}),
		query("order", "Comma-separated `column` or `column.desc`.", object{"type": "string"}),
		query("limit", "At most this many rows (default 100, max 1000).", object{"type": "integer"}),
		query("offset", "Skip this many rows.", object{"type": "integer"}),
		query("count", "`exact` adds an X-Total-Count header.", object{"type": "string", "enum": []string{"exact"}}),
	}
	filters := filterParams(t)
	rows := object{"type": "array", "items": ref(name)}

	item := object{
		"get": object{
			"tags":        []string{t.Name},
			"summary":     "List " + t.Name,
			"operationId": "list_" + t.Name,
			"parameters":  append(params, filters...),
			"responses": object{
				"200":     object{"description": "Matching rows.", "content": jsonContent(rows), "headers": object{"X-Total-Count": object{"schema": object{"type": "integer"}}}},
				"default": ref("Error", "responses"),
			},
		},
	}
	if t.Type == "table" {
		item["post"] = object{
			"tags":        []string{t.Name},
			"summary":     "Insert into " + t.Name,
			"operationId": "insert_" + t.Name,
			"requestBody": object{"required": true, "content": jsonContent(object{"oneOf": []any{ref(name + "Insert"), object{"type": "array", "items": ref(name + "Insert")}}})},
			"responses":   object{"201": object{"description": "The inserted rows.", "content": jsonContent(rows)}, "default": ref("Error", "responses")},
		}
		item["patch"] = object{
			"tags":        []string{t.Name},
			"summary":     "Update " + t.Name + " rows matching the filters (at least one filter is required)",
			"operationId": "update_" + t.Name,
			"parameters":  filters,
			"requestBody": object{"required": true, "content": jsonContent(object{"type": "object", "properties": rowSchema(t, false)["properties"]})},
			"responses":   object{"200": object{"description": "The updated rows.", "content": jsonContent(rows)}, "default": ref("Error", "responses")},
		}
		item["delete"] = object{
			"tags":        []string{t.Name},
			"summary":     "Delete " + t.Name + " rows matching the filters (at least one filter is required)",
			"operationId": "delete_" + t.Name,
			"parameters":  filters,
			"responses":   object{"200": object{"description": "The deleted rows.", "content": jsonContent(rows)}, "default": ref("Error", "responses")},
		}
	}
	paths["/rest/v1/"+projectRef+"/"+t.Name] = item

	var vectors []string
	for _, c := range t.Columns {
		if c.Kind == tursodb.KindVector {
			vectors = append(vectors, c.Name)
		}
	}
	if len(vectors) == 0 {
		return
	}
	nearest := object{"type": "array", "items": object{"allOf": []any{ref(name), object{"type": "object", "properties": object{"_distance": object{"type": "number"}}}}}}
	paths["/rest/v1/"+projectRef+"/"+t.Name+"/nearest"] = object{
		"get": object{
			"tags":        []string{t.Name},
			"summary":     "Rows of " + t.Name + " nearest to a vector",
			"operationId": "nearest_" + t.Name,
			"parameters": append([]any{
				object{"name": "column", "in": "query", "required": true, "schema": object{"type": "string", "enum": vectors}},
				object{"name": "vector", "in": "query", "required": true, "description": "JSON array of numbers, e.g. `[0.1,0.2]`.", "schema": object{"type": "string"}},
				query("k", "How many rows (default 10).", object{"type": "integer"}),
				query("metric", "Distance metric.", object{"type": "string", "enum": []string{"cosine", "l2", "dot"}}),
			}, filters...),
			"responses": object{"200": object{"description": "Rows with `_distance`, nearest first.", "content": jsonContent(nearest)}, "default": ref("Error", "responses")},
		},
	}
}

func filterParams(t tursodb.Table) []any {
	out := make([]any, 0, len(t.Columns))
	for _, c := range t.Columns {
		if c.Kind == tursodb.KindVector || c.Kind == tursodb.KindBlob {
			continue
		}
		out = append(out, query(c.Name, "Filter on "+c.Name+": `op.value` with op eq, neq, gt, gte, lt, lte, like, ilike, is (null/true/false) or in (`in.(a,b)`); prefix `not.` to negate.", object{"type": "string"}))
	}
	return out
}

// clientView is the table as clients see it: without its hidden columns.
func clientView(t tursodb.Table) tursodb.Table {
	cols := make([]tursodb.Column, 0, len(t.Columns))
	for _, c := range t.Columns {
		if !c.Hidden {
			cols = append(cols, c)
		}
	}
	t.Columns = cols
	return t
}

func rowSchema(t tursodb.Table, insert bool) object {
	props := object{}
	var required []string
	for _, c := range t.Columns {
		if insert && (c.ReadOnly || c.Owner) {
			continue
		}
		s := columnSchema(c)
		constrain(s, c)
		switch c.Auto {
		case tursodb.AutoCreated:
			s["description"] = s["description"].(string) + ", set when the row is created"
		case tursodb.AutoUpdated:
			s["description"] = s["description"].(string) + ", set when the row is created and on every update"
		}
		switch {
		case c.Owner:
			s["readOnly"] = true
			s["description"] = s["description"].(string) + ", owner: set to the signed-in user on insert; clients only see their own rows"
		case c.ReadOnly:
			s["readOnly"] = true
			s["description"] = s["description"].(string) + ", read-only (set by hooks or the service role)"
		}
		if !c.NotNull && !c.PrimaryKey {
			s["type"] = []any{s["type"], "null"}
		}
		props[c.Name] = s
		if insert && (c.NotNull && c.Default == nil && !c.PrimaryKey || slices.Contains(c.Rules, "required")) {
			required = append(required, c.Name)
		}
	}
	out := object{"type": "object", "properties": props}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

// constrain adds a column's validation rules to its JSON Schema, so clients
// see the limits a write must meet.
func constrain(s object, c tursodb.Column) {
	numeric := c.Kind == tursodb.KindInteger || c.Kind == tursodb.KindReal || c.Kind == tursodb.KindNumeric ||
		slices.Contains(c.Rules, "integer") || slices.Contains(c.Rules, "numeric")
	list := c.Kind == tursodb.KindJSON && slices.Contains(c.Rules, "array")
	bound := func(lower bool, exclusive bool, n float64) {
		switch {
		case numeric && exclusive && lower:
			s["exclusiveMinimum"] = n
		case numeric && exclusive:
			s["exclusiveMaximum"] = n
		case numeric && lower:
			s["minimum"] = n
		case numeric:
			s["maximum"] = n
		case list && lower:
			s["minItems"] = int(n)
		case list:
			s["maxItems"] = int(n)
		case lower:
			s["minLength"] = int(n)
		default:
			s["maxLength"] = int(n)
		}
	}
	for _, r := range c.Rules {
		name, arg, _ := strings.Cut(r, ":")
		args := strings.Split(arg, ",")
		n, _ := strconv.ParseFloat(args[0], 64)
		switch name {
		case "min", "gte":
			bound(true, false, n)
		case "max", "lte":
			bound(false, false, n)
		case "gt":
			bound(true, !list && numeric, n)
		case "lt":
			bound(false, !list && numeric, n)
		case "size":
			bound(true, false, n)
			bound(false, false, n)
		case "between":
			m, _ := strconv.ParseFloat(args[len(args)-1], 64)
			bound(true, false, n)
			bound(false, false, m)
		case "email":
			s["format"] = "email"
		case "url":
			s["format"] = "uri"
		case "uuid":
			s["format"] = "uuid"
		case "regex":
			if end := strings.LastIndex(arg, "/"); end > 0 {
				pattern := arg[1:end]
				if strings.Contains(arg[end:], "i") {
					pattern = "(?i)" + pattern
				}
				s["pattern"] = pattern
			}
		case "in":
			enum := make([]any, len(args))
			for i, a := range args {
				enum[i] = a
				if f, err := strconv.ParseFloat(a, 64); err == nil && numeric {
					enum[i] = f
				}
			}
			s["enum"] = enum
		}
	}
	if len(c.Rules) > 0 {
		s["description"] = s["description"].(string) + ", rules: " + strings.Join(c.Rules, "|")
	}
}

func columnSchema(c tursodb.Column) object {
	s := object{"description": c.Type}
	switch c.Kind {
	case tursodb.KindInteger:
		s["type"] = "integer"
	case tursodb.KindReal, tursodb.KindNumeric:
		s["type"] = "number"
	case tursodb.KindBoolean:
		s["type"] = "boolean"
	case tursodb.KindJSON:
		s["type"] = "object"
		s["description"] = "JSON (any value)"
	case tursodb.KindDatetime:
		s["type"], s["format"] = "string", "date-time"
	case tursodb.KindDate:
		s["type"], s["format"] = "string", "date"
	case tursodb.KindUUID:
		s["type"], s["format"] = "string", "uuid"
	case tursodb.KindBlob:
		s["type"], s["contentEncoding"] = "string", "base64"
	case tursodb.KindVector:
		s["type"] = "array"
		s["items"] = object{"type": "number"}
		if c.Dimensions > 0 {
			s["minItems"], s["maxItems"] = c.Dimensions, c.Dimensions
		}
		s["description"] = "vector(" + strconv.Itoa(c.Dimensions) + ")"
	default:
		s["type"] = "string"
	}
	if c.PrimaryKey {
		s["description"] = s["description"].(string) + ", primary key"
	}
	if c.References != nil {
		s["description"] = s["description"].(string) + ", references " + c.References.Table + "." + c.References.Column
	}
	return s
}

func authPaths(paths object, projectRef string) {
	password := object{"type": "string", "minLength": 6, "maxLength": 72}
	creds := object{"type": "object", "required": []string{"email", "password"}, "properties": object{
		"email": object{"type": "string", "format": "email"}, "password": password,
	}}
	refresh := object{"type": "object", "required": []string{"refresh_token"}, "properties": object{"refresh_token": object{"type": "string"}}}
	signup := object{"type": "object", "required": []string{"email", "password"}, "properties": object{
		"email": object{"type": "string", "format": "email"}, "password": password, "data": object{"type": "object"},
	}}
	base := "/auth/v1/" + projectRef
	paths[base+"/signup"] = object{"post": object{
		"tags": []string{"auth"}, "summary": "Sign up an end user", "operationId": "signup",
		"requestBody": object{"required": true, "content": jsonContent(signup)},
		"responses":   object{"201": object{"description": "The new session.", "content": jsonContent(ref("Session"))}, "default": ref("Error", "responses")},
	}}
	paths[base+"/token"] = object{"post": object{
		"tags": []string{"auth"}, "summary": "Sign in with email and password, or refresh a session", "operationId": "token",
		"description": "With grant_type=password (the default) send {email, password}. With grant_type=refresh_token send {refresh_token} to get a new access token and a rotated refresh token; reusing an old refresh token more than 30 seconds after it was rotated ends the session (400 invalid_grant).",
		"parameters":  []any{object{"name": "grant_type", "in": "query", "schema": object{"type": "string", "enum": []string{"password", "refresh_token"}, "default": "password"}}},
		"requestBody": object{"required": true, "content": jsonContent(object{"oneOf": []any{creds, refresh}})},
		"responses":   object{"200": object{"description": "A session with a JWT for the user and a refresh token.", "content": jsonContent(ref("Session"))}, "default": ref("Error", "responses")},
	}}
	paths[base+"/logout"] = object{"post": object{
		"tags": []string{"auth"}, "summary": "Sign out: end the session of the JWT sent, or of {refresh_token}", "operationId": "logout",
		"parameters":  []any{object{"name": "scope", "in": "query", "schema": object{"type": "string", "enum": []string{"local", "global", "others"}, "default": "local"}}},
		"requestBody": object{"content": jsonContent(object{"type": "object", "properties": object{"refresh_token": object{"type": "string"}}})},
		"responses":   object{"204": object{"description": "Signed out."}, "default": ref("Error", "responses")},
	}}
	paths[base+"/user"] = object{
		"get": object{
			"tags": []string{"auth"}, "summary": "The signed-in user (send their JWT)", "operationId": "user",
			"responses": object{"200": object{"description": "The user.", "content": jsonContent(ref("User"))}, "default": ref("Error", "responses")},
		},
		"put": object{
			"tags": []string{"auth"}, "summary": "Change the signed-in user's password (ends all their sessions)", "operationId": "updateUser",
			"requestBody": object{"required": true, "content": jsonContent(object{"type": "object", "required": []string{"password", "current_password"}, "properties": object{"password": password, "current_password": object{"type": "string"}}})},
			"responses":   object{"200": object{"description": "A new session for this device.", "content": jsonContent(ref("Session"))}, "default": ref("Error", "responses")},
		},
	}
}

func storagePaths(paths object, projectRef string) {
	objectParams := []any{
		object{"name": "bucket", "in": "path", "required": true, "schema": object{"type": "string"}},
		object{"name": "path", "in": "path", "required": true, "schema": object{"type": "string"}, "description": "The object's path; may contain slashes."},
	}
	binary := object{"application/octet-stream": object{"schema": object{"type": "string", "format": "binary"}}}
	paths["/storage/v1/"+projectRef+"/object/{bucket}/{path}"] = object{
		"parameters": objectParams,
		"get": object{
			"tags": []string{"storage"}, "summary": "Download an object (public buckets need no key)", "operationId": "download_object",
			"responses": object{"200": object{"description": "The file.", "content": binary}, "default": ref("Error", "responses")},
		},
		"put": object{
			"tags": []string{"storage"}, "summary": "Upload an object (raw body, or multipart field `file`)", "operationId": "upload_object",
			"requestBody": object{"required": true, "content": binary},
			"responses":   object{"200": object{"description": "The stored object."}, "default": ref("Error", "responses")},
		},
		"delete": object{
			"tags": []string{"storage"}, "summary": "Delete an object", "operationId": "delete_object",
			"responses": object{"200": object{"description": "Deleted."}, "default": ref("Error", "responses")},
		},
	}
	paths["/storage/v1/"+projectRef+"/render/{bucket}/{path}"] = object{
		"parameters": objectParams,
		"get": object{
			"tags": []string{"storage"}, "summary": "A resized or converted image", "operationId": "render_image",
			"parameters": []any{
				query("width", "Width in pixels.", object{"type": "integer"}),
				query("height", "Height in pixels.", object{"type": "integer"}),
				query("format", "Output format.", object{"type": "string", "enum": []string{"webp", "jpeg", "png"}}),
				query("quality", "1-100.", object{"type": "integer", "minimum": 1, "maximum": 100}),
				query("fit", "How the image fits the box.", object{"type": "string", "enum": []string{"cover", "contain", "fill"}}),
			},
			"responses": object{"200": object{"description": "The image.", "content": object{"image/*": object{"schema": object{"type": "string", "format": "binary"}}}}, "default": ref("Error", "responses")},
		},
	}
}

func functionPath(fn models.Function) object {
	op := func(method string) object {
		o := object{
			"tags":        []string{"functions"},
			"summary":     fn.Slug,
			"operationId": method + "_function_" + strings.ReplaceAll(fn.Slug, "-", "_"),
			"description": fn.Description,
			"responses":   object{"200": object{"description": "Whatever the function returns."}, "default": ref("Error", "responses")},
		}
		if fn.Public {
			o["security"] = []object{{}, {"bearer": []string{}}}
		}
		return o
	}
	post := op("post")
	post["requestBody"] = object{"content": jsonContent(object{"type": "object"})}
	return object{"get": op("get"), "post": post}
}

func query(name, description string, schema object) object {
	return object{"name": name, "in": "query", "required": false, "description": description, "schema": schema}
}

func jsonContent(schema any) object {
	return object{"application/json": object{"schema": schema}}
}

func ref(name string, kind ...string) object {
	k := "schemas"
	if len(kind) > 0 {
		k = kind[0]
	}
	return object{"$ref": "#/components/" + k + "/" + name}
}

func schemaName(table string) string {
	var b strings.Builder
	for part := range strings.SplitSeq(table, "_") {
		if part != "" {
			b.WriteString(strings.ToUpper(part[:1]) + part[1:])
		}
	}
	if b.Len() == 0 {
		return table
	}
	return b.String()
}
