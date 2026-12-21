package mcp

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"unicode/utf8"

	"app/endusers"
	"app/models"
	"app/objects"
	"app/openapi"
	"app/projects"
	"app/quotas"
	"app/realtime"
	"app/services"
)

const maxReadObject = 1 << 20

var accountTools = []tool{
	{
		name:        "list_projects",
		description: "List your projects with their ref, name, table count and size.",
		scope:       models.ScopeProjectsRead,
		account:     true,
		run: func(c *call) (any, error) {
			return projects.Summaries(c.ctx, c.principal.User)
		},
	},
	{
		name:        "create_project",
		description: "Create a project with its own database. Returns the project, its publishable anon key and its service key (shown once: store it safely).",
		params:      object{"name": str("Project name.")},
		required:    []string{"name"},
		scope:       models.ScopeProjectsCreate,
		account:     true,
		run: func(c *call) (any, error) {
			name, err := c.str("name")
			if err != nil {
				return nil, err
			}
			project, anon, service, err := projects.Create(c.ctx, c.principal.User, name)
			if err != nil {
				return nil, err
			}
			return object{"project": project, "anon_key": anon, "service_key": service}, nil
		},
	},
	{
		name:        "delete_project",
		description: "Delete a project with its database, keys, functions, webhooks and files. This cannot be undone.",
		params:      object{"project": str("The project ref.")},
		required:    []string{"project"},
		scope:       models.ScopeProjectsDelete,
		account:     true,
		run: func(c *call) (any, error) {
			ref, err := c.str("project")
			if err != nil {
				return nil, err
			}
			project, err := projects.Find(c.ctx, c.principal.User, ref)
			if err != nil {
				return nil, err
			}
			if err := projects.Delete(c.ctx, &project); err != nil {
				return nil, err
			}
			return object{"deleted": ref}, nil
		},
	},
}

var platformTools = []tool{
	{
		name:        "get_project",
		description: "The project with its stats: tables, rows, size, functions, webhooks, buckets and users. The anon key gets no stats.",
		scope:       models.ScopeDataRead,
		run: func(c *call) (any, error) {
			if c.principal.Role() == models.RoleAnon {
				return object{"project": c.project}, nil
			}
			stats, err := projects.ProjectStats(c.ctx, c.project)
			if err != nil {
				return nil, err
			}
			return object{"project": c.project, "stats": stats}, nil
		},
	},
	{
		name:        "list_tokens",
		description: "List the project's API keys (anon and service) with their scopes. Secrets are not shown, except the publishable anon key.",
		scope:       scopeManage,
		run: func(c *call) (any, error) {
			return projects.Tokens(c.ctx, c.project)
		},
	},
	{
		name:        "create_token",
		description: "Create a project API key. role anon is publishable (default scopes data:read, realtime; it may only hold data:read, data:write and realtime); service is secret (default all scopes). Returns the secret once.",
		params: object{
			"name":       str("A label."),
			"role":       object{"type": "string", "enum": []string{models.RoleAnon, models.RoleService}, "description": "Key role (default service)."},
			"scopes":     object{"type": "array", "items": object{"type": "string", "enum": models.ProjectScopes}, "description": "Scopes (default depends on role)."},
			"expires_at": str("Optional RFC 3339 expiry time."),
		},
		required: []string{"name"},
		scope:    scopeManage,
		run: func(c *call) (any, error) {
			var in projects.NewToken
			if err := c.decode(&in); err != nil {
				return nil, err
			}
			tok, secret, err := projects.CreateToken(c.ctx, c.project, in)
			if err != nil {
				return nil, err
			}
			return object{"token": tok, "secret": secret}, nil
		},
	},
	{
		name:        "delete_token",
		description: "Revoke a project API key by id.",
		params:      object{"id": integer("The token's id (see list_tokens).")},
		required:    []string{"id"},
		scope:       scopeManage,
		run: func(c *call) (any, error) {
			id, err := c.id("id")
			if err != nil {
				return nil, err
			}
			if err := projects.DeleteToken(c.ctx, c.project, id); err != nil {
				return nil, err
			}
			return object{"deleted": id}, nil
		},
	},
	{
		name:        "list_users",
		description: "List the project's end users (people who signed up to the app).",
		params:      object{"limit": integer("How many (default 100)."), "offset": integer("Skip this many.")},
		scope:       models.ScopeAuthAdmin,
		run: func(c *call) (any, error) {
			limit, err := c.int("limit", 100)
			if err != nil {
				return nil, err
			}
			offset, err := c.int("offset", 0)
			if err != nil {
				return nil, err
			}
			db, err := c.db()
			if err != nil {
				return nil, err
			}
			return endusers.List(c.ctx, db, limit, offset)
		},
	},
	{
		name:        "create_user",
		description: "Create an end user with an email and password (6-72 characters). data fills their row in the users table (any of its columns except the system ones: id, email, created_at, last_sign_in_at, email_confirmed_at). They can then sign in at POST /auth/v1/{ref}/token; issue_user_token gives you a session for them right away.",
		params:      object{"email": str("Email address."), "password": str("Password."), "data": anyObject("Values for the users table's own columns, e.g. {\"name\": \"Ada\"}.")},
		required:    []string{"email", "password"},
		scope:       models.ScopeAuthAdmin,
		run: func(c *call) (any, error) {
			var in endusers.NewUser
			if err := c.decode(&in); err != nil {
				return nil, err
			}
			db, err := c.db()
			if err != nil {
				return nil, err
			}
			return endusers.Create(c.ctx, db, in)
		},
	},
	{
		name:        "issue_user_token",
		description: `Sign in as an end user without their password and return their session {access_token, token_type, expires_in, expires_at, refresh_token, user}, the same as POST /auth/v1/{ref}/token. Use the access_token as "Authorization: Bearer <token>" on REST, storage and functions to test what a signed-in user can do (role authenticated: hidden and read_only columns apply, hooks see ctx.User.ID). Pass id or email.`,
		params:      object{"id": str("The user's id."), "email": str("Or the user's email address.")},
		scope:       models.ScopeAuthAdmin,
		run: func(c *call) (any, error) {
			db, err := c.db()
			if err != nil {
				return nil, err
			}
			var user endusers.User
			switch {
			case c.optStr("id") != "":
				user, err = endusers.Find(c.ctx, db, c.optStr("id"))
			case c.optStr("email") != "":
				user, err = endusers.FindByEmail(c.ctx, db, c.optStr("email"))
			default:
				return nil, fmt.Errorf("pass the user's id or email (see list_users, or create_user first)")
			}
			if err != nil {
				return nil, err
			}
			return endusers.StartSession(c.ctx, db, c.project, user, "MCP issue_user_token")
		},
	},
	{
		name:        "sign_out_user",
		description: "Sign an end user out everywhere: end all of their sessions, so no device can refresh its access token. Access tokens already issued keep working until they expire (at most an hour). Pass id or email. Returns {revoked: <number of sessions>}.",
		params:      object{"id": str("The user's id."), "email": str("Or the user's email address.")},
		scope:       models.ScopeAuthAdmin,
		run: func(c *call) (any, error) {
			db, err := c.db()
			if err != nil {
				return nil, err
			}
			var user endusers.User
			switch {
			case c.optStr("id") != "":
				user, err = endusers.Find(c.ctx, db, c.optStr("id"))
			case c.optStr("email") != "":
				user, err = endusers.FindByEmail(c.ctx, db, c.optStr("email"))
			default:
				return nil, fmt.Errorf("pass the user's id or email (see list_users)")
			}
			if err != nil {
				return nil, err
			}
			n, err := endusers.SignOutEverywhere(c.ctx, db, user.ID, "")
			if err != nil {
				return nil, err
			}
			return object{"revoked": n}, nil
		},
	},
	{
		name:        "delete_user",
		description: "Delete an end user by id. This also ends their sessions.",
		params:      object{"id": str("The user's id.")},
		required:    []string{"id"},
		scope:       models.ScopeAuthAdmin,
		run: func(c *call) (any, error) {
			id, err := c.str("id")
			if err != nil {
				return nil, err
			}
			db, err := c.db()
			if err != nil {
				return nil, err
			}
			if err := endusers.Delete(c.ctx, db, id); err != nil {
				return nil, err
			}
			return object{"deleted": id}, nil
		},
	},
	{
		name:        "list_buckets",
		description: "List the project's storage buckets.",
		scope:       models.ScopeDataRead,
		run: func(c *call) (any, error) {
			return services.From(c.ctx).Objects.Buckets(c.ctx, c.project)
		},
	},
	{
		name:        "create_bucket",
		description: "Create a storage bucket with its own read and write rules. " + bucketRulesHelp,
		params:      bucketParams(`Allowed content types, e.g. ["image/*"] (default any).`),
		required:    []string{"name"},
		scope:       models.ScopeDataWrite,
		run: func(c *call) (any, error) {
			if !objects.CanManageBuckets(c.principal) {
				return nil, errors.New(objects.ManageDenial)
			}
			var in objects.BucketInput
			if err := c.decode(&in); err != nil {
				return nil, err
			}
			return services.From(c.ctx).Objects.CreateBucket(c.ctx, c.project, in)
		},
	},
	{
		name:        "update_bucket",
		description: "Change a bucket's read and write rules, limits or allowed types. Only the arguments you pass change. " + bucketRulesHelp,
		params:      bucketParams("Allowed content types; [] allows any."),
		required:    []string{"name"},
		scope:       models.ScopeDataWrite,
		run: func(c *call) (any, error) {
			if !objects.CanManageBuckets(c.principal) {
				return nil, errors.New(objects.ManageDenial)
			}
			var in objects.BucketInput
			if err := c.decode(&in); err != nil {
				return nil, err
			}
			return services.From(c.ctx).Objects.UpdateBucket(c.ctx, c.project, in.Name, in)
		},
	},
	{
		name:        "delete_bucket",
		description: "Delete a bucket and every object in it.",
		params:      object{"name": str("Bucket name.")},
		required:    []string{"name"},
		scope:       models.ScopeDataWrite,
		run: func(c *call) (any, error) {
			if !objects.CanManageBuckets(c.principal) {
				return nil, errors.New(objects.ManageDenial)
			}
			name, err := c.str("name")
			if err != nil {
				return nil, err
			}
			if err := services.From(c.ctx).Objects.DeleteBucket(c.ctx, c.project, name); err != nil {
				return nil, err
			}
			return object{"deleted": name}, nil
		},
	},
	{
		name:        "list_objects",
		description: "List the objects in a bucket by name, optionally under a path prefix. Returns at most limit objects (default and max 1000); page with offset.",
		params:      object{"bucket": str("Bucket name."), "prefix": str("Path prefix, e.g. avatars/."), "limit": integer("At most this many (default 1000)."), "offset": integer("Skip this many.")},
		required:    []string{"bucket"},
		scope:       models.ScopeDataRead,
		run: func(c *call) (any, error) {
			name, err := c.str("bucket")
			if err != nil {
				return nil, err
			}
			store := services.From(c.ctx).Objects
			if _, err := c.readableBucket(name, ""); err != nil {
				return nil, err
			}
			limit, err := c.int("limit", objects.MaxList)
			if err != nil {
				return nil, err
			}
			offset, err := c.int("offset", 0)
			if err != nil {
				return nil, err
			}
			return store.List(c.project.Ref, name, c.optStr("prefix"), limit, max(offset, 0))
		},
	},
	{
		name:        "upload_object",
		description: `Store a file in a bucket, replacing any file at that path. Pass the content as text (content) or as base64 (content_base64) for binary files such as images. Returns the object and its URLs. Example: {"bucket":"docs","path":"readme.txt","content":"Hello"}.`,
		params: object{
			"bucket":         str("Bucket name."),
			"path":           str("Object path inside the bucket, e.g. avatars/42.png."),
			"content":        str("The file as text."),
			"content_base64": str("The file as standard base64 (use for binary files)."),
			"content_type":   str("MIME type (default: detected from the name and content)."),
		},
		required: []string{"bucket", "path"},
		scope:    models.ScopeDataWrite,
		run: func(c *call) (any, error) {
			bucket, path, err := c.objectPath()
			if err != nil {
				return nil, err
			}
			var body []byte
			switch {
			case c.args["content_base64"] != nil:
				body, err = base64.StdEncoding.DecodeString(c.optStr("content_base64"))
				if err != nil {
					return nil, fmt.Errorf("content_base64 is not valid base64: %v", err)
				}
			case c.args["content"] != nil:
				body = []byte(c.optStr("content"))
			default:
				return nil, fmt.Errorf("pass the file as content (text) or content_base64")
			}
			store := services.From(c.ctx).Objects
			b, err := c.writableBucket(bucket, path)
			if err != nil {
				return nil, err
			}
			if err := quotas.CheckStorage(c.ctx, c.project); err != nil {
				return nil, err
			}
			obj, err := store.Put(c.ctx, c.project, b, objects.Upload{Name: path, Body: bytes.NewReader(body), ContentType: c.optStr("content_type"), Actor: c.principal.Actor("mcp")})
			if err != nil {
				return nil, err
			}
			quotas.Forget(c.ctx, c.project.UserID)
			return object{"object": obj, "urls": objectURLs(c, b, path)}, nil
		},
	},
	{
		name:        "read_object",
		description: "Read a stored file (up to 1 MiB). Text comes back as content, anything else as content_base64.",
		params:      object{"bucket": str("Bucket name."), "path": str("Object path.")},
		required:    []string{"bucket", "path"},
		scope:       models.ScopeDataRead,
		run: func(c *call) (any, error) {
			bucket, path, err := c.objectPath()
			if err != nil {
				return nil, err
			}
			if _, err := c.readableBucket(bucket, path); err != nil {
				return nil, err
			}
			file, obj, err := services.From(c.ctx).Objects.File(c.project.Ref, bucket, path)
			if err != nil {
				return nil, err
			}
			if obj.Size > maxReadObject {
				return nil, fmt.Errorf("the object is %d bytes; read_object returns at most %d (download it from its URL instead)", obj.Size, maxReadObject)
			}
			f, err := os.Open(file)
			if err != nil {
				return nil, err
			}
			defer f.Close()
			data, err := io.ReadAll(f)
			if err != nil {
				return nil, err
			}
			out := object{"object": obj}
			if utf8.Valid(data) {
				out["content"] = string(data)
			} else {
				out["content_base64"] = base64.StdEncoding.EncodeToString(data)
			}
			return out, nil
		},
	},
	{
		name:        "delete_object",
		description: "Delete a stored file and its cached image renders.",
		params:      object{"bucket": str("Bucket name."), "path": str("Object path.")},
		required:    []string{"bucket", "path"},
		scope:       models.ScopeDataWrite,
		run: func(c *call) (any, error) {
			bucket, path, err := c.objectPath()
			if err != nil {
				return nil, err
			}
			b, err := c.writableBucket(bucket, path)
			if err != nil {
				return nil, err
			}
			if err := services.From(c.ctx).Objects.Remove(c.ctx, c.project, b, path, c.principal.Actor("mcp")); err != nil {
				return nil, err
			}
			return object{"deleted": bucket + "/" + path}, nil
		},
	},
	{
		name:        "get_object_url",
		description: "The download URL of a stored file and, for images, a render URL that resizes or converts it. Public buckets need no key; private ones need a service key or a signed-in user's JWT (not the anon key).",
		params: object{
			"bucket":  str("Bucket name."),
			"path":    str("Object path."),
			"width":   integer("Render width in pixels."),
			"height":  integer("Render height in pixels."),
			"format":  object{"type": "string", "enum": []string{"webp", "jpeg", "png"}, "description": "Render format."},
			"quality": integer("Render quality, 1-100."),
			"fit":     object{"type": "string", "enum": []string{"cover", "contain", "fill"}, "description": "How the render fits the box."},
		},
		required: []string{"bucket", "path"},
		scope:    models.ScopeDataRead,
		run: func(c *call) (any, error) {
			bucket, path, err := c.objectPath()
			if err != nil {
				return nil, err
			}
			b, err := c.readableBucket(bucket, path)
			if err != nil {
				return nil, err
			}
			return objectURLs(c, b, path), nil
		},
	},
	{
		name:        "rename_project",
		description: "Change the project's display name (its ref stays the same).",
		params:      object{"name": str("The new name.")},
		required:    []string{"name"},
		scope:       scopeManage,
		run: func(c *call) (any, error) {
			name, err := c.str("name")
			if err != nil {
				return nil, err
			}
			if err := projects.Rename(c.ctx, c.project, name); err != nil {
				return nil, err
			}
			return c.project, nil
		},
	},
	{
		name:        "set_project_features",
		description: "Show or hide optional sections of the project's dashboard sidebar: true shows one, false hides it unless the project already uses it. Only the human dashboard changes; every API and MCP tool keeps working. Returns each feature with enabled, in_use and visible.",
		params:      featureParams(),
		scope:       scopeManage,
		run: func(c *call) (any, error) {
			changes := map[string]bool{}
			for _, f := range projects.Features {
				if _, ok := c.args[f.Key]; !ok {
					continue
				}
				var on bool
				if err := c.arg(f.Key, &on); err != nil {
					return nil, err
				}
				changes[f.Key] = on
			}
			if err := projects.SetFeatures(c.ctx, c.project, changes); err != nil {
				return nil, err
			}
			return projects.FeatureStates(c.ctx, c.project)
		},
	},
	{
		name:        "get_realtime_info",
		description: "How apps receive live changes: the project's WebSocket URL and its message protocol (table subscriptions with filters, broadcast, presence).",
		scope:       models.ScopeDataRead,
		run: func(c *call) (any, error) {
			return realtimeGuide(c), nil
		},
	},
}

func featureParams() object {
	params := object{}
	for _, f := range projects.Features {
		params[f.Key] = boolean(f.Description + ".")
	}
	return params
}

const bucketRulesHelp = `read_access: public (anyone with the URL), authenticated (any signed-in end user), owner (default; end users read only their own folder "{user_id}/..."), service (service key and dashboard only). ` +
	`write_access (upload, overwrite, delete): owner (default; end users write only under "{user_id}/"), authenticated, service. The anon key never writes; the service role always can. ` +
	`Limits for end users (null restores the default, 0 removes the limit): file_size_limit 50 MB (applies to everyone, capped by the install), user_uploads_per_minute 60, bucket_uploads_per_minute 1000 (deletes are limited at the same rates, counted apart), max_objects_per_user 1000, max_bytes_per_user none.`

func bucketParams(typesHelp string) object {
	limit := func(help string) object {
		return object{"type": []string{"integer", "null"}, "minimum": 0, "description": help}
	}
	return object{
		"name":                      str("Bucket name."),
		"read_access":               object{"type": "string", "enum": models.ReadAccessRules, "description": "Who may download files (default owner)."},
		"write_access":              object{"type": "string", "enum": models.WriteAccessRules, "description": "Who may upload, overwrite and delete files (default owner)."},
		"public":                    boolean(`Shorthand for read_access "public".`),
		"file_size_limit":           limit("Largest file in bytes (default 50 MB; 0 = the install's ceiling)."),
		"allowed_mime_types":        stringList(typesHelp),
		"user_uploads_per_minute":   limit("Uploads per end user per minute (default 60)."),
		"bucket_uploads_per_minute": limit("Uploads per minute by all end users together (default 1000)."),
		"max_objects_per_user":      limit("Files each end user may keep in the bucket (default 1000)."),
		"max_bytes_per_user":        limit("Bytes each end user may keep in the bucket (default no limit)."),
	}
}

func (c *call) readableBucket(name, path string) (models.Bucket, error) {
	b, err := services.From(c.ctx).Objects.Bucket(c.ctx, c.project, name)
	if err != nil {
		return b, fmt.Errorf("%w (see list_buckets or create_bucket)", err)
	}
	if !objects.CanRead(c.principal, b, path) {
		return b, errors.New(objects.Denial(c.principal, b, false))
	}
	return b, nil
}

func (c *call) writableBucket(name, path string) (models.Bucket, error) {
	b, err := services.From(c.ctx).Objects.Bucket(c.ctx, c.project, name)
	if err != nil {
		return b, fmt.Errorf("%w (see list_buckets or create_bucket)", err)
	}
	if !objects.CanWrite(c.principal, b, path) {
		return b, errors.New(objects.Denial(c.principal, b, true))
	}
	return b, nil
}

func (c *call) objectPath() (string, string, error) {
	bucket, err := c.str("bucket")
	if err != nil {
		return "", "", err
	}
	path, err := c.str("path")
	return bucket, path, err
}

func objectURLs(c *call, b models.Bucket, path string) object {
	base := openapi.BaseURL(c.ctx) + "/storage/v1/" + c.project.Ref
	escaped := (&url.URL{Path: b.Name + "/" + path}).EscapedPath()
	out := object{"url": base + "/object/" + escaped, "public": b.Public, "read_access": b.ReadAccess}

	q := url.Values{}
	for _, k := range []string{"width", "height", "quality"} {
		if n, err := c.int(k, 0); err == nil && n > 0 {
			q.Set(k, strconv.Itoa(n))
		}
	}
	for _, k := range []string{"format", "fit"} {
		if v := c.optStr(k); v != "" {
			q.Set(k, v)
		}
	}
	render := base + "/render/" + escaped
	if len(q) > 0 {
		render += "?" + q.Encode()
	}
	out["render_url"] = render
	if !b.Public {
		out["note"] = "private bucket (read_access " + b.ReadAccess + "): send Authorization: Bearer <key> (or ?apikey=) with a service key or a signed-in user's JWT; the anon key only reads public buckets"
	}
	return out
}

func realtimeGuide(c *call) object {
	return object{
		"url":    openapi.WebSocketURL(openapi.BaseURL(c.ctx)) + "/realtime/v1/" + c.project.Ref + "?apikey=<key with the realtime scope>",
		"limits": object{"subscriptions_per_connection": realtime.MaxSubscriptions, "channels_per_connection": realtime.MaxChannels},
		"client_messages": []string{
			`{"type":"subscribe","id":"s1","table":"posts","events":["INSERT","UPDATE","DELETE"],"filter":"author_id=eq.42"}  (table "*" for all tables; filter ops eq, neq, gt, gte, lt, lte, in)`,
			`{"type":"unsubscribe","id":"s1"}`,
			`{"type":"join","channel":"room1","presence":{"name":"Ada"}}`,
			`{"type":"leave","channel":"room1"}`,
			`{"type":"broadcast","channel":"room1","event":"cursor","payload":{"x":1}}  (reaches the channel's other members)`,
			`{"type":"ping"}`,
		},
		"server_messages": []string{
			`{"type":"ack","id":"s1"}`,
			`{"type":"change","id":"s1","change":{"project","table","type","record","old_record","source","commit_timestamp"}}`,
			`{"type":"presence","channel":"room1","members":[{"id":"<connection id>","presence":{...}}]}`,
			`{"type":"broadcast","channel":"room1","event":"cursor","payload":{...}}`,
			`{"type":"error","id":"s1","message":"..."}`,
			`{"type":"pong"}`,
		},
	}
}
