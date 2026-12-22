package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"app/activity"
	"app/agentdocs"
	"app/functions"
	"app/models"
	"app/openapi"
	"app/services"
	"app/webhooks"
)

var hooksParam = object{
	"type": "array",
	"description": `When the function's Hook runs, e.g. [{"table":"orders","event":"before_insert"},{"table":"orders","event":"after_insert"}]. Replaces the current hooks. ` +
		"before_select runs for every client read of the table (anon key and end users, never the service role): scope it with w.Where/w.Filter/w.Or or deny it with tidepool.Reject. " +
		"Write phases: before_* runs in the write's transaction before the row is written (validate, tidepool.Reject, change w.New); " +
		"after_* runs in the same transaction once the row is stored (w.New has its id; write to other tables with ctx.DB atomically, or Reject to roll everything back); " +
		"on_* runs after commit, asynchronously (emails, ctx.Fetch; cannot reject). " +
		`Storage: table "storage.<bucket>" (or "storage.*") with before_upload (w.New has bucket, name, size, content_type; tidepool.Reject refuses the file), on_upload or on_delete (async; on_delete's file is in w.Old).`,
	"items": object{
		"type": "object",
		"properties": object{
			"table": str(`Table name, "*" for every table, or "storage.<bucket>" / "storage.*" for storage events.`),
			"event": object{"type": "string", "enum": slices.Concat(functions.Events, functions.StorageEvents)},
		},
		"required": []string{"table", "event"},
	},
}

var schedulesParam = object{
	"type":  "array",
	"items": object{"type": "string"},
	"description": `When the function's Job runs on a timer: up to 10 cron expressions in UTC, e.g. ["*/5 * * * *", "0 9 * * mon-fri"]. ` +
		"Five fields (minute hour day-of-month month day-of-week) with *, lists, ranges, steps and month/day names, or @hourly, @daily, @weekly, @monthly, @yearly. " +
		"Each firing queues a job for func Job (Job.Schedule set, payload null), with the same retries and logs as ctx.Queue. Replaces the current schedules; [] removes them.",
}

func functionParams(slugDescription string) object {
	return object{
		"slug":        str(slugDescription),
		"source":      str("Go source: package main, import \"tidepool\", with func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) for HTTP, func Hook(ctx *tidepool.Context, w *tidepool.Write) error for hooks and/or func Job(ctx *tidepool.Context, job *tidepool.Job) error for queued jobs and schedules. Call get_sdk_reference first."),
		"description": str("What the function does."),
		"http":        boolean("Serve Handle at /functions/v1/{ref}/{slug}. Defaults to true, except for a source that only has func Hook: pass false for a hook-only function."),
		"public":      boolean("Allow calls without a key (default false)."),
		"enabled":     boolean("Run the function (default true)."),
		"hooks":       hooksParam,
		"schedules":   schedulesParam,
		"tests":       str("Go tests for the function: package main, import \"tidepool\", with one or more func TestName(t *tidepool.T) (see Testing in get_sdk_reference). Each runs on an empty copy of the project's database. Required with source, unless the function already has tests that still fit. \"\" removes them."),
		"skip_tests":  boolean("Deploy without tests, or although they fail. Only for code that tests can't cover, or an urgent fix (default false)."),
	}
}

// tested refuses new code without tests: agents are asked to prove that
// what they deploy works.
func tested(in functions.Input, saved string) error {
	if in.Tests != nil {
		saved = *in.Tests
	}
	if in.Source == nil || in.SkipTests || strings.TrimSpace(saved) != "" {
		return nil
	}
	return errors.New("nothing was deployed: pass tests along with source, with one or more func TestName(t *tidepool.T) (see Testing in get_sdk_reference). Pass skip_tests: true only for code that tests can't cover")
}

func templateParam() object {
	names := make([]string, len(functions.Templates))
	desc := "Start from a template when no source is given (it also sets http, hooks and schedules unless you pass them):"
	for i, t := range functions.Templates {
		names[i] = t.Name
		desc += " " + t.Name + ": " + t.Description
	}
	return object{"type": "string", "enum": names, "description": desc}
}

var functionTools = []tool{
	{
		name:        "list_functions",
		description: "List the project's Go functions with their triggers (HTTP URL, hooks, schedules with the next run), state and build errors.",
		scope:       models.ScopeFunctions,
		run: func(c *call) (any, error) {
			fns, err := functions.List(c.ctx, c.project)
			if err != nil {
				return nil, err
			}
			out := make([]object, len(fns))
			for i, fn := range fns {
				out[i] = summary(c, fn)
			}
			return out, nil
		},
	},
	{
		name:        "get_function",
		description: "Get a function with its source and tests.",
		params:      object{"slug": str("The function's slug.")},
		required:    []string{"slug"},
		scope:       models.ScopeFunctions,
		run: func(c *call) (any, error) {
			fn, err := c.function()
			if err != nil {
				return nil, err
			}
			out := summary(c, fn)
			out["source"], out["tests"] = fn.Source, fn.Tests
			return out, nil
		},
	},
	{
		name:        "create_function",
		description: "Create a Go function: an HTTP endpoint (Handle), hooks (Hook) on table writes and/or a background worker (Job) for queued jobs and cron schedules. It deploys when saved. Pass source with tests (read get_sdk_reference first) or a template. The tests run first: when the code does not build or a test fails, nothing is deployed and you get the failures.",
		params: func() object {
			p := functionParams("Unique name: lowercase letters, digits, - and _.")
			p["template"] = templateParam()
			return p
		}(),
		required: []string{"slug"},
		scope:    models.ScopeFunctions,
		run: func(c *call) (any, error) {
			var in functions.Input
			if err := c.decode(&in); err != nil {
				return nil, err
			}
			if err := tested(in, ""); err != nil {
				return nil, err
			}
			fn, err := services.From(c.ctx).Functions.Create(c.ctx, c.project, in)
			if err != nil {
				return nil, err
			}
			return built(c, fn)
		},
	},
	{
		name:        "update_function",
		description: "Change a function's source, tests, description, hooks, schedules, http, public or enabled flags (only the arguments you pass change). Saving deploys it. New source needs tests, its own or the ones the function already has; they run first, and when the code does not build or a test fails the live version stays and you get the failures.",
		params: func() object {
			p := functionParams("The function to change.")
			p["new_slug"] = str("Rename the function.")
			return p
		}(),
		required: []string{"slug"},
		scope:    models.ScopeFunctions,
		run: func(c *call) (any, error) {
			fn, err := c.function()
			if err != nil {
				return nil, err
			}
			var in functions.Input
			if err := c.decode(&in); err != nil {
				return nil, err
			}
			if err := tested(in, fn.Tests); err != nil {
				return nil, err
			}
			in.Slug = nil
			if s := c.optStr("new_slug"); s != "" {
				in.Slug = &s
			}
			fn, err = services.From(c.ctx).Functions.Update(c.ctx, c.project, fn, in)
			if err != nil {
				return nil, err
			}
			return built(c, fn)
		},
	},
	{
		name:        "delete_function",
		description: "Delete a function, its hooks, schedules, queued jobs and logs.",
		params:      object{"slug": str("The function's slug.")},
		required:    []string{"slug"},
		scope:       models.ScopeFunctions,
		run: func(c *call) (any, error) {
			fn, err := c.function()
			if err != nil {
				return nil, err
			}
			if err := services.From(c.ctx).Functions.Delete(c.ctx, c.project, fn); err != nil {
				return nil, err
			}
			return object{"deleted": fn.Slug}, nil
		},
	},
	{
		name:        "run_tests",
		description: "Run the tests of all the project's functions (default), of one function, or a single test. Every test gets an empty copy of the project's database, so nothing touches real data. Returns a report per function with tests: {function, ok, passed, failed, error, tests: [{name, ok, failures: [{line, message}], logs}]}. Run them after changing tables, or a function that others use.",
		params:      object{"slug": str("Only this function's tests."), "name": str("Only the test with this name, e.g. TestRejectsEmptyOrders.")},
		scope:       models.ScopeFunctions,
		run: func(c *call) (any, error) {
			fns, err := functions.List(c.ctx, c.project)
			if err != nil {
				return nil, err
			}
			if c.optStr("slug") != "" {
				fn, err := c.function()
				if err != nil {
					return nil, err
				}
				if fn.Tests == "" {
					return nil, fmt.Errorf("function %s has no tests: add them with update_function", fn.Slug)
				}
				fns = []models.Function{fn}
			}
			return services.From(c.ctx).Functions.RunTests(c.ctx, c.project, fns, c.optStr("name"))
		},
	},
	{
		name:        "invoke_function",
		description: "Test-run a function. For HTTP pass method/path/query/headers/body and get {status, headers, body, logs, error}. For a hook pass event (e.g. before_insert or after_insert), table, new and old rows and get {accepted, status, error, new, logs}; everything the hook writes is rolled back. A before_select hook also returns the scope it set (groups of {column, op, value}; every group must hold, any condition in a group); pass user to test it as a client. It runs as you (the service role) unless user says otherwise, e.g. {\"role\":\"anon\"} or {\"role\":\"authenticated\",\"id\":\"<user id>\"}. For a Job pass job (the payload) or schedule (a cron expression) and get {ok, error, logs}; it runs once now, without the queue or retries. To test the whole chain for real, use insert_rows or queue_job.",
		params: object{
			"slug":     str("The function's slug."),
			"method":   str("HTTP method (default GET, or POST with a body)."),
			"path":     str("Path after the slug, e.g. /items/1."),
			"query":    anyObject("Query parameters (name → value)."),
			"headers":  anyObject("Request headers (name → value)."),
			"body":     object{"description": "Request body: a JSON value, or a string sent as is."},
			"event":    object{"type": "string", "enum": slices.Concat(functions.Events, functions.StorageEvents), "description": "Test the Hook with a fake write instead of HTTP."},
			"table":    str("Table of the fake write (default: the table of the function's hook for event)."),
			"new":      anyObject("w.New of the fake write."),
			"old":      anyObject("w.Old of the fake write."),
			"job":      object{"description": "Test the Job with this payload (any JSON value) instead of HTTP."},
			"schedule": str("Test the Job as a firing of this cron expression (payload null)."),
			"user": object{
				"type":        "object",
				"description": "Who calls, as ctx.User (default: you, with role service).",
				"properties": object{
					"role":   object{"type": "string", "enum": []string{"anon", "authenticated", "service"}, "description": "Default authenticated with an id, else anon."},
					"id":     str("End user id (see list_users)."),
					"email":  str("End user email."),
					"claims": anyObject("JWT claims."),
				},
			},
		},
		required: []string{"slug"},
		scope:    models.ScopeFunctions,
		run: func(c *call) (any, error) {
			fn, err := c.function()
			if err != nil {
				return nil, err
			}
			for _, name := range []string{"query", "headers"} {
				if m, ok := c.args[name].(map[string]any); ok {
					for k, v := range m {
						if _, isString := v.(string); !isString && v != nil {
							m[k] = fmt.Sprint(v)
						}
					}
				}
			}
			var in functions.TestInput
			if err := c.decode(&in); err != nil {
				return nil, err
			}
			return services.From(c.ctx).Functions.Test(c.ctx, c.project, fn, in, functions.UserOf(c.principal))
		},
	},
	{
		name:        "list_schedules",
		description: "Every cron schedule in the project with its function, whether it is enabled and its next run (UTC).",
		scope:       models.ScopeFunctions,
		run: func(c *call) (any, error) {
			return functions.Schedules(c.ctx, c.project)
		},
	},
	{
		name:        "queue_job",
		description: "Queue a job for a function's Job, as ctx.Queue does: it runs in the background within a second (or after delay_seconds), is retried up to 3 times with backoff on error, and is logged with trigger job. Returns the queued job.",
		params: object{
			"slug":          str("The function whose Job runs."),
			"payload":       object{"description": "Any JSON value, read with job.JSON(&v). At most 64 KiB."},
			"delay_seconds": integer("Run after this many seconds (default 0)."),
		},
		required: []string{"slug"},
		scope:    models.ScopeFunctions,
		run: func(c *call) (any, error) {
			fn, err := c.function()
			if err != nil {
				return nil, err
			}
			var in functions.QueueInput
			if err := c.decode(&in); err != nil {
				return nil, err
			}
			return services.From(c.ctx).Functions.Enqueue(c.ctx, c.project, fn, in)
		},
	},
	{
		name:        "list_jobs",
		description: "Jobs that are pending, running or failed (out of attempts), newest first, with attempts and last_error. Successful jobs are removed; read get_function_logs for their output.",
		params: object{
			"slug":   str("Only this function's jobs."),
			"status": object{"type": "string", "enum": []string{models.JobPending, models.JobRunning, models.JobFailed}, "description": "Only jobs with this status."},
			"limit":  integer("How many (default 50)."),
		},
		scope: models.ScopeFunctions,
		run: func(c *call) (any, error) {
			limit, err := c.int("limit", 50)
			if err != nil {
				return nil, err
			}
			return functions.Jobs(c.ctx, c.project, functions.JobFilter{Function: c.optStr("slug"), Status: c.optStr("status"), Limit: limit})
		},
	},
	{
		name:        "retry_job",
		description: "Run a failed job again now, with its attempts reset.",
		params:      object{"id": integer("The job's id (see list_jobs).")},
		required:    []string{"id"},
		scope:       models.ScopeFunctions,
		run: func(c *call) (any, error) {
			job, err := c.job()
			if err != nil {
				return nil, err
			}
			return functions.RetryJob(c.ctx, job)
		},
	},
	{
		name:        "delete_job",
		description: "Delete a pending or failed job so it never runs (again).",
		params:      object{"id": integer("The job's id (see list_jobs).")},
		required:    []string{"id"},
		scope:       models.ScopeFunctions,
		run: func(c *call) (any, error) {
			job, err := c.job()
			if err != nil {
				return nil, err
			}
			if err := functions.DeleteJob(c.ctx, job); err != nil {
				return nil, err
			}
			return object{"deleted": job.ID}, nil
		},
	},
	{
		name:        "get_project_logs",
		description: "The project's activity log, newest first: failed client API requests (REST, auth, storage, functions; with method, path, status and error), function invocations, job and schedule runs, and webhook deliveries, each with level ok or error. Check it after a change to see whether everything works. Page with before (the id of the last entry you got).",
		params: object{
			"source": object{"type": "string", "enum": []string{activity.SourceAPI, activity.SourceFunction, activity.SourceJob, activity.SourceWebhook}, "description": "Only this source (default all)."},
			"level":  object{"type": "string", "enum": []string{activity.LevelOK, activity.LevelError}, "description": "Only successes or only errors (default both)."},
			"limit":  integer("How many entries (default 50, at most 200)."),
			"before": str("Entries older than this entry id, e.g. fn-12."),
		},
		scope: models.ScopeFunctions,
		run: func(c *call) (any, error) {
			limit, err := c.int("limit", 50)
			if err != nil {
				return nil, err
			}
			return activity.List(c.ctx, c.project, activity.Filter{Source: c.optStr("source"), Level: c.optStr("level"), Limit: limit, Before: c.optStr("before")})
		},
	},
	{
		name:        "list_hooks",
		description: "Which tables have which hooks: every {table, event} with its phase (before, after, on), operation and function, in the order they run.",
		scope:       models.ScopeFunctions,
		run: func(c *call) (any, error) {
			return functions.Triggers(c.ctx, c.project)
		},
	},
	{
		name:        "get_function_logs",
		description: "Read a function's latest invocations and ctx.Log lines, newest first.",
		params:      object{"slug": str("The function's slug."), "limit": integer("How many entries (default 50).")},
		required:    []string{"slug"},
		scope:       models.ScopeFunctions,
		run: func(c *call) (any, error) {
			fn, err := c.function()
			if err != nil {
				return nil, err
			}
			limit, err := c.int("limit", 50)
			if err != nil {
				return nil, err
			}
			return functions.Logs(c.ctx, fn, limit)
		},
	},
	{
		name:        "get_sdk_reference",
		description: "The Go functions SDK reference (Markdown): triggers, Context, DB, Request, Write, Job, ctx.Queue, Reject, allowed imports and examples. Read it before writing a function.",
		run: func(c *call) (any, error) {
			return functions.Reference, nil
		},
	},
	{
		name:        "get_docs",
		description: "A Tidepool docs page as Markdown. Use js-client when writing frontend code against this project, hooks for business rules and read scoping, auth for end-user sessions, realtime, storage, rest, functions-sdk for the Go SDK.",
		params:      object{"page": object{"type": "string", "enum": docSlugs(), "description": "The page."}},
		required:    []string{"page"},
		run: func(c *call) (any, error) {
			page, err := c.str("page")
			if err != nil {
				return nil, err
			}
			md, ok := agentdocs.Markdown(page, openapi.BaseURL(c.ctx))
			if !ok {
				return nil, fmt.Errorf("unknown page %q: use one of %s", page, strings.Join(docSlugs(), ", "))
			}
			return md, nil
		},
	},
	{
		name:        "set_secret",
		description: "Create or replace a project secret. Functions read it with ctx.Env(name). Values cannot be read back.",
		params:      object{"name": str("Secret name, e.g. STRIPE_KEY."), "value": str("Secret value.")},
		required:    []string{"name", "value"},
		scope:       models.ScopeFunctions,
		run: func(c *call) (any, error) {
			name, err := c.str("name")
			if err != nil {
				return nil, err
			}
			value, ok := c.args["value"].(string)
			if !ok {
				return nil, fmt.Errorf("argument %q must be a string", "value")
			}
			return services.From(c.ctx).Functions.SetSecret(c.ctx, c.project, name, value)
		},
	},
	{
		name:        "list_secrets",
		description: "List the names of the project's secrets.",
		scope:       models.ScopeFunctions,
		run: func(c *call) (any, error) {
			return functions.Secrets(c.ctx, c.project)
		},
	},
	{
		name:        "delete_secret",
		description: "Delete a project secret.",
		params:      object{"name": str("Secret name.")},
		required:    []string{"name"},
		scope:       models.ScopeFunctions,
		run: func(c *call) (any, error) {
			name, err := c.str("name")
			if err != nil {
				return nil, err
			}
			if err := services.From(c.ctx).Functions.DeleteSecret(c.ctx, c.project, name); err != nil {
				return nil, err
			}
			return object{"deleted": name}, nil
		},
	},
	{
		name:        "get_openapi",
		description: "The project's OpenAPI 3.1 document (REST per table, auth, storage, HTTP functions), generated from the live schema.",
		params:      object{"format": object{"type": "string", "enum": []string{"json", "yaml"}, "description": "Output format (default json)."}},
		scope:       models.ScopeDataRead,
		run: func(c *call) (any, error) {
			doc, err := openapi.Document(c.ctx, c.project)
			if err != nil || c.optStr("format") != "yaml" {
				return doc, err
			}
			b, err := openapi.YAML(doc)
			return string(b), err
		},
	},
	{
		name:        "get_llms_txt",
		description: "A compact Markdown guide to the project for agents: URLs, keys, every table with example calls, realtime protocol and the functions SDK.",
		scope:       models.ScopeDataRead,
		run: func(c *call) (any, error) {
			return openapi.LLMs(c.ctx, c.project)
		},
	},
}

var webhookParams = object{
	"name":    str("A label."),
	"url":     str("Where to POST changes (http or https). Loopback, private and link-local addresses are refused unless the install sets TIDEPOOL_ALLOW_PRIVATE_NETWORK."),
	"table":   str(`Table to watch, or "*" for every table (default).`),
	"events":  object{"type": "array", "items": object{"type": "string", "enum": webhooks.Events}, "description": "Events to send (default all)."},
	"headers": anyObject("Extra request headers (name → value)."),
	"enabled": boolean("Send deliveries (default true)."),
}

var webhookTools = []tool{
	{
		name:        "list_webhooks",
		description: "List the project's webhooks.",
		scope:       models.ScopeWebhooks,
		run: func(c *call) (any, error) {
			return webhooks.List(c.ctx, c.project)
		},
	},
	{
		name:        "create_webhook",
		description: "Create a webhook that POSTs row changes as {type, table, record, old_record, project, commit_timestamp}, signed with X-Tidepool-Signature: sha256=<HMAC of the body>. Returns the signing secret once.",
		params:      webhookParams,
		required:    []string{"url"},
		scope:       models.ScopeWebhooks,
		run: func(c *call) (any, error) {
			var in webhooks.Input
			if err := c.decode(&in); err != nil {
				return nil, err
			}
			created, err := webhooks.Create(c.ctx, c.project, in)
			return watched(c, created, err)
		},
	},
	{
		name:        "update_webhook",
		description: "Change a webhook (only the arguments you pass change).",
		params: func() object {
			p := object{"id": integer("The webhook's id.")}
			for k, v := range webhookParams {
				p[k] = v
			}
			return p
		}(),
		required: []string{"id"},
		scope:    models.ScopeWebhooks,
		run: func(c *call) (any, error) {
			wh, err := c.webhook()
			if err != nil {
				return nil, err
			}
			var in webhooks.Input
			if err := c.decode(&in); err != nil {
				return nil, err
			}
			updated, err := webhooks.Update(c.ctx, wh, in)
			return watched(c, updated, err)
		},
	},
	{
		name:        "delete_webhook",
		description: "Delete a webhook and its delivery log.",
		params:      object{"id": integer("The webhook's id.")},
		required:    []string{"id"},
		scope:       models.ScopeWebhooks,
		run: func(c *call) (any, error) {
			wh, err := c.webhook()
			if err != nil {
				return nil, err
			}
			if err := webhooks.Delete(c.ctx, wh); err != nil {
				return nil, err
			}
			return object{"deleted": wh.ID}, nil
		},
	},
	{
		name:        "list_webhook_deliveries",
		description: "Recent delivery attempts (status, response, error), newest first, for one webhook or all.",
		params:      object{"id": integer("Only this webhook's deliveries."), "limit": integer("How many (default 50).")},
		scope:       models.ScopeWebhooks,
		run: func(c *call) (any, error) {
			id, err := c.int("id", 0)
			if err != nil {
				return nil, err
			}
			limit, err := c.int("limit", 50)
			if err != nil {
				return nil, err
			}
			return webhooks.Deliveries(c.ctx, c.project, int64(id), limit)
		},
	},
	{
		name:        "rotate_webhook_secret",
		description: "Give a webhook a new signing secret, for example after the old one leaked. Returns the new secret once; deliveries are signed with it from now on.",
		params:      object{"id": integer("The webhook's id.")},
		required:    []string{"id"},
		scope:       models.ScopeWebhooks,
		run: func(c *call) (any, error) {
			wh, err := c.webhook()
			if err != nil {
				return nil, err
			}
			return webhooks.RotateSecret(c.ctx, wh)
		},
	},
	{
		name:        "test_webhook",
		description: "Send a sample TEST event to a webhook now and return the delivery.",
		params:      object{"id": integer("The webhook's id.")},
		required:    []string{"id"},
		scope:       models.ScopeWebhooks,
		run: func(c *call) (any, error) {
			wh, err := c.webhook()
			if err != nil {
				return nil, err
			}
			return services.From(c.ctx).Webhooks.Test(c.ctx, c.project, wh)
		},
	},
}

func (c *call) function() (models.Function, error) {
	slug, err := c.str("slug")
	if err != nil {
		return models.Function{}, err
	}
	return functions.Find(c.ctx, c.project, slug)
}

func (c *call) job() (models.FunctionJob, error) {
	id, err := c.id("id")
	if err != nil {
		return models.FunctionJob{}, err
	}
	return functions.FindJob(c.ctx, c.project, id)
}

func (c *call) webhook() (models.Webhook, error) {
	id, err := c.id("id")
	if err != nil {
		return models.Webhook{}, err
	}
	return webhooks.Find(c.ctx, c.project, id)
}

func summary(c *call, fn models.Function) object {
	out := object{
		"slug":        fn.Slug,
		"description": fn.Description,
		"http":        fn.HTTP,
		"public":      fn.Public,
		"enabled":     fn.Enabled,
		"hooks":       fn.Hooks.V,
		"schedules":   fn.Schedules.V,
		"next_run":    functions.NextRun(fn),
		"version":     fn.Version,
		"build_error": fn.BuildError,
		"updated_at":  fn.UpdatedAt,
	}
	if fn.HTTP {
		out["url"] = openapi.BaseURL(c.ctx) + "/functions/v1/" + c.project.Ref + "/" + fn.Slug
	}
	return out
}

// built reports a saved function, as an error when it does not build so the
// agent sees it must fix the code, with warnings for hooks on tables that
// don't exist (yet).
func built(c *call, fn models.Function) (any, error) {
	if fn.BuildError != nil {
		return nil, fmt.Errorf("function %s was saved (version %d) but does not build, fix the source with update_function:\n%s", fn.Slug, fn.Version, *fn.BuildError)
	}
	out := summary(c, fn)
	var warnings []string
	for _, h := range fn.Hooks.V {
		if c.missingTable(h.Table) {
			warnings = append(warnings, fmt.Sprintf("hook %s on %s: there is no table %s yet, so it won't run until one is created", h.Event, h.Table, h.Table))
		}
	}
	if len(warnings) > 0 {
		out["warnings"] = warnings
	}
	return out, nil
}

// missingTable reports whether table names no table (yet); "*" matches all.
func (c *call) missingTable(table string) bool {
	if table == "" || table == "*" {
		return false
	}
	db, err := c.db()
	if err != nil {
		return false
	}
	names, err := db.TableNames(c.ctx)
	return err == nil && !slices.Contains(names, table)
}

// watched adds a warning to a saved webhook that watches a missing table.
func watched(c *call, wh any, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(wh)
	if err != nil {
		return nil, err
	}
	var out object
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	if table, _ := out["table"].(string); c.missingTable(table) {
		out["warnings"] = []string{fmt.Sprintf("there is no table %s yet, so this webhook gets no events until one is created", table)}
	}
	return out, nil
}

func docSlugs() []string {
	out := make([]string, len(agentdocs.Pages))
	for i, p := range agentdocs.Pages {
		out[i] = p.Slug
	}
	return out
}
