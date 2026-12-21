package functions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"app/access"
	"app/functions/tidepool"
	"app/models"
)

// Reply is the HTTP response a function produced.
type Reply struct {
	Status     int               `json:"status"`
	Headers    map[string]string `json:"headers"`
	Body       []byte            `json:"-"`
	Logs       []string          `json:"logs"`
	Error      string            `json:"error,omitempty"`
	DurationMS float64           `json:"duration_ms"`
}

// ErrNotFound is returned for an unknown, disabled or non-HTTP function.
var ErrNotFound = errors.New("function not found")

// Lookup returns the function slug of the project with ref.
func (rt *Runtime) Lookup(ctx context.Context, ref, slug string) (models.Function, error) {
	state, err := rt.state(ctx, ref)
	if err != nil {
		return models.Function{}, err
	}
	if state == nil {
		return models.Function{}, ErrNotFound
	}
	fn, ok := state.function(slug)
	if !ok {
		return models.Function{}, ErrNotFound
	}
	return fn, nil
}

// Serve calls fn's Handle with req. trigger is "http" for real requests and
// "test" for test runs from the dashboard or an agent.
func (rt *Runtime) Serve(ctx context.Context, ref string, fn models.Function, req *tidepool.Request, user tidepool.User, trigger string) (Reply, error) {
	state, err := rt.state(ctx, ref)
	if err != nil {
		return Reply{}, err
	}
	if state == nil {
		return Reply{}, ErrNotFound
	}
	if req.Path == "" {
		req.Path = "/"
	}
	if req.Query == nil {
		req.Query = map[string]string{}
	}
	if req.Headers == nil {
		req.Headers = map[string]string{}
	}

	res := rt.invoke(ctx, invocation{state: state, fn: fn, trigger: trigger, entry: entryHandle, timeout: HTTPTimeout, user: user, req: req})
	reply := render(res)
	rt.record(ctx, fn, trigger, Result{Err: res.Err, Logs: res.Logs, Duration: res.Duration}, reply.Status)
	return reply, nil
}

func render(res Result) Reply {
	reply := Reply{Status: http.StatusOK, Headers: map[string]string{}, Logs: res.Logs, DurationMS: ms(res.Duration)}
	if reply.Logs == nil {
		reply.Logs = []string{}
	}

	if res.Err != nil {
		reply.Status = statusOf(res.Err, http.StatusOK)
		reply.Error = res.Err.Error()
		reply.Headers["Content-Type"] = "application/json"
		code := "function_error"
		switch {
		case reply.Status == http.StatusGatewayTimeout:
			code = "timeout"
		case errors.Is(res.Err, errMemory) || reply.Status == http.StatusServiceUnavailable:
			code = "out_of_memory"
		case errors.As(res.Err, new(*tidepool.Error)):
			code = "rejected"
		}
		reply.Body = errorBody(code, reply.Error)
		return reply
	}

	body := res.Value
	if r, ok := body.(*tidepool.Response); ok && r != nil {
		if r.Status != 0 {
			reply.Status = r.Status
		}
		for k, v := range r.Headers {
			reply.Headers[http.CanonicalHeaderKey(k)] = v
		}
		body = r.Body
	}

	switch b := body.(type) {
	case nil:
		if reply.Status == http.StatusOK {
			reply.Status = http.StatusNoContent
		}
	case []byte:
		reply.Body = b
		setDefault(reply.Headers, "Content-Type", "application/octet-stream")
	case string:
		reply.Body = []byte(b)
		setDefault(reply.Headers, "Content-Type", "text/plain; charset=utf-8")
	default:
		encoded, err := json.Marshal(b)
		if err != nil {
			reply.Status = http.StatusInternalServerError
			reply.Error = fmt.Sprintf("encoding the response as JSON: %v", err)
			reply.Headers = map[string]string{"Content-Type": "application/json"}
			reply.Body = errorBody("function_error", reply.Error)
			return reply
		}
		reply.Body = encoded
		setDefault(reply.Headers, "Content-Type", "application/json")
	}
	return reply
}

// UserOf describes the caller of a public function to the SDK.
func UserOf(p *access.Principal) tidepool.User {
	switch {
	case p == nil || (p.User == nil && p.Token == nil && p.EndUser == nil):
		return tidepool.User{Role: models.RoleAnon}
	case p.EndUser != nil:
		return tidepool.User{Role: p.EndUser.Role, ID: p.EndUser.ID, Email: p.EndUser.Email, Claims: p.EndUser.Claims}
	}
	return tidepool.User{Role: p.Role()}
}

// errorBody is the error envelope of a failed function: code rejected for
// tidepool.Reject (with its status), as hooks answer on REST.
func errorBody(code, message string) []byte {
	b, _ := json.Marshal(map[string]any{"error": map[string]any{"code": code, "message": message}})
	return b
}

func setDefault(h map[string]string, key, value string) {
	if h[key] == "" {
		h[key] = value
	}
}

func ms(d time.Duration) float64 {
	return float64(d.Microseconds()) / 1000
}
