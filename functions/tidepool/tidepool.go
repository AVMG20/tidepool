// Package tidepool is the SDK that Go functions import as "tidepool". The
// runtime builds its values; functions only read them and call their methods.
package tidepool

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
)

// Context is the first argument of Handle and Hook.
type Context struct {
	DB       *DB
	User     User
	Project  string
	Function string

	ctx   context.Context
	env   map[string]string
	fetch *http.Client
	mu    sync.Mutex
	logs  []string
}

// User is the caller: role "service", "anon" or "authenticated", the end
// user's id and the claims of their JWT.
type User struct {
	Role   string         `json:"role"`
	ID     string         `json:"id"`
	Email  string         `json:"email"`
	Claims map[string]any `json:"claims"`
}

// Options builds a Context. It is used by the runtime, not by functions.
type Options struct {
	Ctx      context.Context
	DB       *DB
	User     User
	Project  string
	Function string
	Env      map[string]string
	Fetch    *http.Client
}

func NewContext(o Options) *Context {
	return &Context{DB: o.DB, User: o.User, Project: o.Project, Function: o.Function, ctx: o.Ctx, env: o.Env, fetch: o.Fetch}
}

// Env returns a project secret, or "" when it is not set.
func (c *Context) Env(name string) string {
	return c.env[name]
}

// Log records a line in the function's logs.
func (c *Context) Log(args ...any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.logs) < maxLogLines {
		c.logs = append(c.logs, strings.TrimSuffix(fmt.Sprintln(args...), "\n"))
	}
}

// Logf records a formatted line in the function's logs.
func (c *Context) Logf(format string, args ...any) {
	c.Log(fmt.Sprintf(format, args...))
}

// Logs returns the lines logged so far.
func (c *Context) Logs() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.logs...)
}

const maxLogLines = 100

// Request is an HTTP request to /functions/v1/{ref}/{slug}. Path is the part
// after the slug ("/" when empty).
type Request struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Query   map[string]string `json:"query"`
	Headers map[string]string `json:"headers"`
	Body    []byte            `json:"-"`
}

// Header returns a request header, case-insensitively.
func (r *Request) Header(name string) string {
	if v, ok := r.Headers[http.CanonicalHeaderKey(name)]; ok {
		return v
	}
	for k, v := range r.Headers {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// JSON decodes the request body into v.
func (r *Request) JSON(v any) error {
	if len(r.Body) == 0 {
		return Reject(http.StatusBadRequest, "the request has no JSON body")
	}
	if err := json.Unmarshal(r.Body, v); err != nil {
		return Reject(http.StatusBadRequest, "invalid JSON body: "+err.Error())
	}
	return nil
}

// Text returns the request body as a string.
func (r *Request) Text() string {
	return string(r.Body)
}

// Response lets Handle choose the status and headers. Returning any other
// value from Handle sends it as JSON with status 200 (a string or []byte is
// sent as is).
type Response struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    any               `json:"body"`
}

// JSON responds with body encoded as JSON.
func JSON(status int, body any) *Response {
	return &Response{Status: status, Headers: map[string]string{"Content-Type": "application/json"}, Body: body}
}

// Text responds with a plain-text body.
func Text(status int, body string) *Response {
	return &Response{Status: status, Headers: map[string]string{"Content-Type": "text/plain; charset=utf-8"}, Body: body}
}

// Redirect responds with a 302 redirect to url.
func Redirect(url string) *Response {
	return &Response{Status: http.StatusFound, Headers: map[string]string{"Location": url}}
}

// Write is the row write a hook runs for. Phase is before, after or on; Op
// is insert, update or delete. In before hooks New holds the values being
// written (nil for deletes) and may be changed; in after and on hooks it is
// the stored row. Old holds the previous row for updates and deletes.
type Write struct {
	Phase  string         `json:"phase"`
	Op     string         `json:"op"`
	Table  string         `json:"table"`
	New    map[string]any `json:"new"`
	Old    map[string]any `json:"old"`
	User   User           `json:"user"`
	Source string         `json:"source"`
}

// Error is an error with an HTTP status, made by Reject.
type Error struct {
	Status  int    `json:"status"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

// Reject stops the request or write with status and a message the client sees.
func Reject(status int, message string) error {
	if status < 400 || status > 599 {
		status = http.StatusUnprocessableEntity
	}
	return &Error{Status: status, Message: message}
}
