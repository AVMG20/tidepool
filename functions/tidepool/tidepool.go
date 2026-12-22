// Package tidepool is the SDK that Go functions import as "tidepool". The
// runtime builds its values; functions only read them and call their methods.
package tidepool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Context is the first argument of Handle, Hook and Job.
type Context struct {
	DB       *DB
	User     User
	Project  string
	Function string

	ctx   context.Context
	env   map[string]string
	fetch *http.Client
	queue QueueFunc
	key   []byte
	mu    sync.Mutex
	logs  []string
	// logged counts the bytes of logs, against maxLogBytes.
	logged int
}

// QueueFunc queues a job for function's Job, run after delay. The runtime
// provides it.
type QueueFunc func(function string, payload any, delay time.Duration) error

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
	Queue    QueueFunc
	// Key is the project's 32-byte key for Encrypt and Decrypt.
	Key []byte
}

func NewContext(o Options) *Context {
	return &Context{DB: o.DB, User: o.User, Project: o.Project, Function: o.Function, ctx: o.Ctx, env: o.Env, fetch: o.Fetch, queue: o.Queue, key: o.Key}
}

// Queue queues a job for the Job of function (a slug of this project) with
// payload encoded as JSON. Queued from a before or after hook, the job only
// exists if the write commits.
func (c *Context) Queue(function string, payload any) error {
	return c.QueueIn(0, function, payload)
}

// QueueIn queues a job like Queue that runs no earlier than delay from now.
func (c *Context) QueueIn(delay time.Duration, function string, payload any) error {
	if c.queue == nil {
		return errors.New("jobs cannot be queued here")
	}
	return c.queue(function, payload, delay)
}

// Job is a queued run of a function's Job: queued with ctx.Queue or the
// API (Schedule is ""), or by one of the function's schedules (Schedule is
// the cron expression and Payload is null).
type Job struct {
	ID          int64           `json:"id"`
	Function    string          `json:"function"`
	Schedule    string          `json:"schedule"`
	Payload     json.RawMessage `json:"payload"`
	Attempt     int             `json:"attempt"`
	MaxAttempts int             `json:"max_attempts"`
	QueuedAt    time.Time       `json:"queued_at"`
}

// JSON decodes the job's payload into v.
func (j *Job) JSON(v any) error {
	if err := json.Unmarshal(j.Payload, v); err != nil {
		return fmt.Errorf("invalid job payload: %w", err)
	}
	return nil
}

// Env returns a project secret, or "" when it is not set.
func (c *Context) Env(name string) string {
	return c.env[name]
}

// Log records a line in the function's logs. A run keeps its first
// maxLogLines lines and maxLogBytes, each line cut at maxLogLine bytes.
func (c *Context) Log(args ...any) {
	CheckPrint(args...)
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.logs) >= maxLogLines || c.logged >= maxLogBytes {
		return
	}
	line := strings.TrimSuffix(fmt.Sprintln(args...), "\n")
	line = cut(line, min(maxLogLine, maxLogBytes-c.logged))
	c.logs = append(c.logs, line)
	c.logged += len(line)
}

// cut shortens s to at most n bytes, at a rune boundary, marking the cut
// with an ellipsis.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	n = max(n-len("…"), 0)
	for i := 0; i < utf8.UTFMax-1 && n > 0 && !utf8.RuneStart(s[n]); i++ {
		n--
	}
	return strings.ToValidUTF8(s[:n], "\uFFFD") + "…"
}

// Logf records a formatted line in the function's logs.
func (c *Context) Logf(format string, args ...any) {
	CheckPrint(args...)
	c.Log(fmt.Sprintf(format, args...))
}

// Logs returns the lines logged so far.
func (c *Context) Logs() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.logs...)
}

const (
	maxLogLines = 100
	maxLogLine  = 2 << 10
	maxLogBytes = 16 << 10
)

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
//
// A before_select hook gets a Write with Op "select" and no rows: it scopes
// a client's read of the table with Where, Filter and Or.
type Write struct {
	Phase  string         `json:"phase"`
	Op     string         `json:"op"`
	Table  string         `json:"table"`
	New    map[string]any `json:"new"`
	Old    map[string]any `json:"old"`
	User   User           `json:"user"`
	Source string         `json:"source"`

	scope [][]Cond
}

// Cond is one column condition of a read scope, made by Eq, Neq, Gt, Gte,
// Lt, Lte, In and Is.
type Cond struct {
	Column string `json:"column"`
	Op     string `json:"op"`
	Value  any    `json:"value"`
}

// Eq matches rows whose column equals value (nil matches NULL).
func Eq(column string, value any) Cond {
	if value == nil {
		return Is(column, nil)
	}
	return Cond{Column: column, Op: "eq", Value: value}
}

// Neq matches rows whose column is set and differs from value.
func Neq(column string, value any) Cond { return Cond{Column: column, Op: "neq", Value: value} }

// Gt matches rows whose column is greater than value.
func Gt(column string, value any) Cond { return Cond{Column: column, Op: "gt", Value: value} }

// Gte matches rows whose column is at least value.
func Gte(column string, value any) Cond { return Cond{Column: column, Op: "gte", Value: value} }

// Lt matches rows whose column is less than value.
func Lt(column string, value any) Cond { return Cond{Column: column, Op: "lt", Value: value} }

// Lte matches rows whose column is at most value.
func Lte(column string, value any) Cond { return Cond{Column: column, Op: "lte", Value: value} }

// In matches rows whose column is one of values; a single slice argument is
// spread. In with no values matches nothing.
func In(column string, values ...any) Cond {
	if len(values) == 1 {
		switch list := values[0].(type) {
		case []any:
			values = list
		case []string:
			values = make([]any, len(list))
			for i, v := range list {
				values[i] = v
			}
		case []int:
			values = make([]any, len(list))
			for i, v := range list {
				values[i] = v
			}
		case []int64:
			values = make([]any, len(list))
			for i, v := range list {
				values[i] = v
			}
		}
	}
	return Cond{Column: column, Op: "in", Value: append([]any{}, values...)}
}

// Is matches rows whose column is NULL (value nil), true or false.
func Is(column string, value any) Cond {
	if value == nil {
		value = "null"
	}
	return Cond{Column: column, Op: "is", Value: value}
}

// Where limits a before_select hook's read to rows whose column equals value
// (nil matches NULL). Every Where, Filter and Or must hold, together with the
// client's own filters.
func (w *Write) Where(column string, value any) {
	w.Or(Eq(column, value))
}

// Filter limits a read to rows matching column op value, with op one of eq,
// neq, gt, gte, lt, lte, in (value a list) and is (nil, true or false).
func (w *Write) Filter(column, op string, value any) {
	if op == "in" {
		w.Or(In(column, value))
		return
	}
	w.Or(Cond{Column: column, Op: op, Value: value})
}

// Or limits a read to rows matching at least one of conds, e.g.
// w.Or(tidepool.Eq("public", true), tidepool.Eq("user_id", ctx.User.ID)).
// Or with no conditions matches nothing.
func (w *Write) Or(conds ...Cond) {
	w.scope = append(w.scope, append([]Cond{}, conds...))
}

// Scope returns the conditions a before_select hook added: every group
// must hold, and a group holds when any of its conditions does.
func (w *Write) Scope() [][]Cond {
	return w.scope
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
