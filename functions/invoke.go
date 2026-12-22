package functions

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"app/functions/tidepool"
	"app/models"
	"app/tursodb"
)

// TestInput is a test run: an HTTP request, with Event set a fake write
// for the function's Hook, or with Job or Schedule set a run of its Job.
type TestInput struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Query   map[string]string `json:"query"`
	Headers map[string]string `json:"headers"`
	Body    json.RawMessage   `json:"body"`

	Event string         `json:"event"`
	Table string         `json:"table"`
	New   map[string]any `json:"new"`
	Old   map[string]any `json:"old"`

	// Job is the payload of a test job; Schedule runs Job as if that
	// schedule fired (with a null payload).
	Job      json.RawMessage `json:"job"`
	Schedule string          `json:"schedule"`

	// User runs the test as someone else than the caller, such as an anon
	// client or a signed-in end user: {role, id, email, claims}.
	User *tidepool.User `json:"user"`
}

// TestReply is the outcome of an HTTP test run. Body is JSON when the
// function answered JSON, otherwise text.
type TestReply struct {
	Status     int               `json:"status"`
	Headers    map[string]string `json:"headers"`
	Body       any               `json:"body"`
	Logs       []string          `json:"logs"`
	Error      string            `json:"error,omitempty"`
	DurationMS float64           `json:"duration_ms"`
}

// Test runs fn once without publishing it, as the given caller. It returns a
// TestReply for HTTP runs, a HookTest for hook runs and a JobTest for jobs.
func (rt *Runtime) Test(ctx context.Context, project *models.Project, fn models.Function, in TestInput, user tidepool.User) (any, error) {
	if in.User != nil {
		var err error
		if user, err = testUser(*in.User); err != nil {
			return nil, err
		}
	}
	if in.Job != nil || in.Schedule != "" {
		schedule := ""
		if in.Schedule != "" {
			s, err := ParseSchedule(in.Schedule)
			if err != nil {
				return nil, fmt.Errorf("%w: %w", tursodb.ErrInvalid, err)
			}
			schedule = s.Expr
		}
		return rt.TestJob(ctx, project, fn, in.Job, schedule)
	}
	if in.Event != "" {
		if !slices.Contains(Events, in.Event) && !slices.Contains(StorageEvents, in.Event) {
			return nil, fmt.Errorf("%w: event %q must be one of %v or %v", tursodb.ErrInvalid, in.Event, Events, StorageEvents)
		}
		table := in.Table
		for _, h := range fn.Hooks.V {
			if table == "" && h.Event == in.Event && h.Table != "*" {
				table = h.Table
			}
		}
		if table == "" {
			return nil, fmt.Errorf("%w: table is required to test a hook", tursodb.ErrInvalid)
		}
		return rt.TestHook(ctx, project, fn, in.Event, table, in.New, in.Old, user)
	}

	body := []byte(in.Body)
	var text string
	if json.Unmarshal(in.Body, &text) == nil {
		body = []byte(text)
	}
	if strings.TrimSpace(string(in.Body)) == "null" {
		body = nil
	}
	method := strings.ToUpper(in.Method)
	if method == "" {
		method = "GET"
		if len(body) > 0 {
			method = "POST"
		}
	}
	headers := map[string]string{}
	for k, v := range in.Headers {
		headers[http.CanonicalHeaderKey(k)] = v
	}
	if len(body) > 0 && headers["Content-Type"] == "" && json.Valid(body) {
		headers["Content-Type"] = "application/json"
	}

	path := in.Path
	if path != "" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	reply, err := rt.Serve(ctx, project.Ref, fn, &tidepool.Request{Method: method, Path: path, Query: in.Query, Headers: headers, Body: body}, user, "test")
	if err != nil {
		return nil, err
	}

	out := TestReply{Status: reply.Status, Headers: reply.Headers, Logs: reply.Logs, Error: reply.Error, DurationMS: reply.DurationMS}
	if strings.HasPrefix(reply.Headers["Content-Type"], "application/json") && json.Valid(reply.Body) {
		out.Body = json.RawMessage(reply.Body)
	} else if len(reply.Body) > 0 {
		out.Body = string(reply.Body)
	}
	return out, nil
}

// testUser fills in the role of a user a test runs as: authenticated with
// an id, otherwise anon.
func testUser(user tidepool.User) (tidepool.User, error) {
	if user.Role == "" {
		user.Role = "authenticated"
		if user.ID == "" {
			user.Role = models.RoleAnon
		}
	}
	if !slices.Contains([]string{models.RoleAnon, "authenticated", models.RoleService}, user.Role) {
		return user, fmt.Errorf("%w: user.role must be anon, authenticated or service", tursodb.ErrInvalid)
	}
	return user, nil
}
