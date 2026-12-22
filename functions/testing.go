package functions

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"app/activity"
	"app/functions/tidepool"
	"app/models"
	"app/objects"
	"app/tursodb"
)

// errStop ends a test case: t.Fatal panics with it.
var errStop = errors.New("the test was stopped")

// T is what a function's tests get, as tidepool.T. Its own calls act as the
// service role; As gives a client that acts as someone else.
type T struct {
	TestClient
	// DB is the test's database, as functions see it.
	DB *tidepool.DB

	name     string
	line     int
	finished bool
	start    time.Time
	duration time.Duration
	failures []TestFailure
	logs     []string
}

// testbed is one test's world: a runtime on a database of its own, with
// queued jobs and outbound requests recorded instead of sent.
type testbed struct {
	ctx     context.Context
	rt      *Runtime
	db      *tursodb.DB
	state   *projectState
	fn      models.Function
	service tidepool.User
	room    *atomic.Int64 // bytes left for the run's report

	mu      sync.Mutex
	cases   []*T
	current *T
	jobs    []*tidepool.Job
	calls   []*TestCall
	fakes   []fakeFetch
}

type fakeFetch struct {
	url   string
	reply Reply
}

func (b *testbed) test(name string) *T {
	name = activity.Truncate(name, 200)
	t := &T{
		TestClient: TestClient{bed: b, user: b.service},
		DB:         tidepool.NewDB(b.ctx, b.db, nil, tursodb.Actor{Role: models.RoleService, Source: "function"}, nil),
		name:       name,
		start:      time.Now(),
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.cases = append(b.cases, t)
	b.current = t
	return t
}

// do runs one test case. A panic fails that case only.
func (t *T) do(fn func(*T)) {
	defer func() {
		r := recover()
		t.bed.mu.Lock()
		defer t.bed.mu.Unlock()
		t.duration = time.Since(t.start)
		if t.finished = t.bed.ctx.Err() == nil; t.finished && r != nil && r != errStop {
			t.failed("panic after this line: " + tidepool.PanicText(r))
		}
	}()
	fn(t)
}

// At notes the line of the call that follows. The runtime adds it to every
// call a test makes on its T, so failures can name their line.
func (t *T) At(line int) *T {
	t.bed.mu.Lock()
	defer t.bed.mu.Unlock()
	t.line = line
	t.bed.current = t
	return t
}

// Run runs fn as a case of its own within the test. Cases share the test's
// database, and one that fails doesn't stop the others.
func (t *T) Run(name string, fn func(t *T)) {
	if t.bed.ctx.Err() != nil {
		panic(errStop)
	}
	if !t.bed.reserve(name) {
		t.Fatalf("too many cases: a test run's report may take %d KiB", maxTestReport>>10)
	}
	t.bed.test(t.name + "/" + name).do(fn)
}

func (t *T) fail(message string) {
	t.bed.mu.Lock()
	defer t.bed.mu.Unlock()
	t.failed(message)
}

// failed is fail with the testbed locked.
func (t *T) failed(message string) {
	message = cutMessage(message)
	if !t.bed.reserve(message) {
		if len(t.failures) > 0 {
			return
		}
		message = "failed, but the test run's report has no room left for why"
	}
	t.failures = append(t.failures, TestFailure{Line: t.line, Message: message})
}

// Error fails the test and carries on; Fatal also ends it.
func (t *T) Error(args ...any) { t.fail(line(args)) }

func (t *T) Errorf(format string, args ...any) {
	tidepool.CheckPrint(args...)
	t.fail(fmt.Sprintf(format, args...))
}

func (t *T) Fatal(args ...any) {
	t.Error(args...)
	panic(errStop)
}

func (t *T) Fatalf(format string, args ...any) {
	t.Errorf(format, args...)
	panic(errStop)
}

// Log adds a line to the test's output.
func (t *T) Log(args ...any) { t.bed.log(t, line(args)) }

func (t *T) Logf(format string, args ...any) {
	tidepool.CheckPrint(args...)
	t.bed.log(t, fmt.Sprintf(format, args...))
}

func line(args []any) string {
	tidepool.CheckPrint(args...)
	return strings.TrimSuffix(fmt.Sprintln(args...), "\n")
}

// Equal fails the test unless got and want are the same JSON, so numbers
// compare by value whatever their type.
func (t *T) Equal(got, want any) {
	g, gotErr := plainJSON(got)
	w, wantErr := plainJSON(want)
	if err := errors.Join(gotErr, wantErr); err != nil {
		t.Errorf("t.Equal compares values as JSON: %v", err)
		return
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("got %s, want %s", showJSON(g), showJSON(w))
	}
}

// Setenv sets a secret for this test; no real ones are set.
func (t *T) Setenv(name, value string) {
	// A copy, as a hook that timed out may still be reading the old one.
	secrets := maps.Clone(t.bed.state.secrets)
	secrets[name] = value
	t.bed.state.secrets = secrets
}

// Seed inserts rows as the service role and returns them as stored. The
// test ends when the write fails.
func (t *T) Seed(table string, rows ...map[string]any) []map[string]any {
	actor := tursodb.Actor{Role: models.RoleService, Source: "test"}
	if schema, err := t.bed.db.Schema(t.bed.ctx, table); err == nil && schema.HasSystemColumns() {
		actor.Role = tursodb.RoleAuth // only Tidepool Auth may add users
		for i, row := range rows {
			rows[i] = map[string]any{"created_at": time.Now().UTC().Format(time.RFC3339)}
			maps.Copy(rows[i], row)
		}
	}
	res := t.bed.insert(actor, table, rows)
	if res.Error != "" {
		t.Fatalf("seeding %s: %s", table, res.Error)
	}
	return res.Rows
}

// Rows returns the rows of table matching where (nil for all of them).
func (t *T) Rows(table string, where tidepool.Where) []map[string]any {
	t.bed.settle()
	rows, err := t.DB.Select(table, tidepool.Query{Where: where, Limit: tursodb.MaxLimit})
	if err != nil {
		t.Fatalf("reading %s: %v", table, err)
	}
	return rows
}

// Job runs the function's Job once with payload.
func (t *T) Job(payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("the job's payload does not encode as JSON: %v", err)
	}
	return t.bed.job(data, "")
}

// Schedule runs the function's Job as if the cron expression expr fired.
func (t *T) Schedule(expr string) error {
	s, err := ParseSchedule(expr)
	if err != nil {
		t.Fatal(err)
	}
	return t.bed.job(nil, s.Expr)
}

// Jobs returns the jobs queued so far. They are recorded, not run.
func (t *T) Jobs() []*tidepool.Job {
	t.bed.settle()
	t.bed.mu.Lock()
	defer t.bed.mu.Unlock()
	return slices.Clone(t.bed.jobs)
}

// FakeFetch answers ctx.Fetch calls to URLs starting with url; the longest
// match wins, then the latest. Calls without a fake fail.
func (t *T) FakeFetch(url string, res *tidepool.Response) {
	if res == nil {
		res = &tidepool.Response{}
	}
	reply := render(Result{Value: res})
	reply.Status = cmp.Or(res.Status, http.StatusOK)
	t.bed.mu.Lock()
	defer t.bed.mu.Unlock()
	t.bed.fakes = append(t.bed.fakes, fakeFetch{url: url, reply: reply})
}

// Fetched returns the outbound requests made so far.
func (t *T) Fetched() []*TestCall {
	t.bed.settle()
	t.bed.mu.Lock()
	defer t.bed.mu.Unlock()
	return slices.Clone(t.bed.calls)
}

// As returns a client that acts as user: an end user with an ID, otherwise
// the anon key.
func (t *T) As(user tidepool.User) TestClient {
	user, err := testUser(user)
	if err != nil {
		t.Fatal(err)
	}
	if user.Email != "" && claim(user.Claims, "email") == "" {
		claims := map[string]any{"email": user.Email}
		maps.Copy(claims, user.Claims)
		user.Claims = claims
	}
	return TestClient{bed: t.bed, user: user}
}

// TestClient calls the function and reads and writes tables the way an
// app's client does, with hooks, rules and read scopes applied.
type TestClient struct {
	bed  *testbed
	user tidepool.User
}

// TestResult is what a TestClient call answered: Body is the decoded JSON
// (or the text) of a function's response, Rows are the rows of a table call.
type TestResult struct {
	Status  int
	Error   string
	Headers map[string]string
	Body    any
	Rows    []map[string]any

	raw []byte
}

// JSON decodes the response body into v.
func (r *TestResult) JSON(v any) error { return json.Unmarshal(r.raw, v) }

// Text returns the response body as a string.
func (r *TestResult) Text() string { return string(r.raw) }

// Get calls the function's Handle; path may have a query string.
func (c TestClient) Get(path string) *TestResult { return c.Call("GET", path, nil, nil) }

// Post calls the function's Handle with body, encoded as in Call.
func (c TestClient) Post(path string, body any) *TestResult { return c.Call("POST", path, body, nil) }

// Call calls the function's Handle. body is nil, a string, []byte, or any
// value to send as JSON.
func (c TestClient) Call(method, path string, body any, headers map[string]string) *TestResult {
	u, err := url.Parse("/" + strings.TrimPrefix(path, "/"))
	if err != nil {
		return &TestResult{Status: http.StatusBadRequest, Error: err.Error()}
	}
	req := &tidepool.Request{Method: strings.ToUpper(method), Path: u.Path, Query: map[string]string{}, Headers: map[string]string{}}
	for k := range u.Query() {
		req.Query[k] = u.Query().Get(k)
	}
	switch b := body.(type) {
	case nil:
	case string:
		req.Body = []byte(b)
	case []byte:
		req.Body = b
	default:
		if req.Body, err = json.Marshal(b); err != nil {
			return &TestResult{Status: http.StatusBadRequest, Error: err.Error()}
		}
		req.Headers["Content-Type"] = "application/json"
	}
	for k, v := range headers {
		req.Headers[http.CanonicalHeaderKey(k)] = v
	}

	reply, err := c.bed.rt.Serve(c.bed.ctx, c.bed.state.project.Ref, c.bed.fn, req, c.user, "test")
	if err != nil {
		return failed(err)
	}
	c.bed.settle()
	res := &TestResult{Status: reply.Status, Error: reply.Error, Headers: reply.Headers, raw: reply.Body}
	if json.Unmarshal(reply.Body, &res.Body) != nil && len(reply.Body) > 0 {
		res.Body = string(reply.Body)
	}
	return res
}

// Insert adds rows to a table, as a POST to the REST API does.
func (c TestClient) Insert(table string, rows ...map[string]any) *TestResult {
	return c.bed.insert(c.actor(), table, rows)
}

// Update sets values on the rows matching where.
func (c TestClient) Update(table string, where tidepool.Where, values map[string]any) *TestResult {
	var sent map[string]any
	if err := asSent(values, &sent); err != nil {
		return failed(err)
	}
	rows, err := c.bed.db.Update(c.bed.ctx, table, tidepool.Filters(where), sent, c.actor())
	return c.bed.written(http.StatusOK, rows, err)
}

// Delete removes the rows matching where.
func (c TestClient) Delete(table string, where tidepool.Where) *TestResult {
	rows, err := c.bed.db.Delete(c.bed.ctx, table, tidepool.Filters(where), c.actor())
	return c.bed.written(http.StatusOK, rows, err)
}

// Select reads rows, limited by the table's owner column and before_select
// hooks unless the client is the service role.
func (c TestClient) Select(table string, q tidepool.Query) *TestResult {
	query, err := tidepool.DataQuery(q)
	if err != nil {
		return failed(err)
	}
	query.Actor = c.actor()
	rows, _, err := c.bed.db.Select(c.bed.ctx, table, query)
	return c.bed.written(http.StatusOK, rows, err)
}

// Upload runs the hooks of a file upload to bucket. No file is stored, and
// the bucket's own rules aren't checked.
func (c TestClient) Upload(bucket, name, contentType string, size int64) *TestResult {
	ref, obj := c.bed.state.project.Ref, objects.Object{Bucket: bucket, Name: name, ContentType: contentType, Size: size}
	if err := c.bed.rt.BeforeUpload(c.bed.ctx, ref, obj, c.actor()); err != nil {
		return failed(err)
	}
	c.bed.rt.StorageChanged(ref, "on_upload", obj, c.actor())
	return c.bed.written(http.StatusOK, nil, nil)
}

func (c TestClient) actor() tursodb.Actor {
	return tursodb.Actor{Role: c.user.Role, UserID: c.user.ID, Claims: c.user.Claims, Source: "rest"}
}

func (b *testbed) insert(actor tursodb.Actor, table string, rows []map[string]any) *TestResult {
	var sent []map[string]any
	if err := asSent(rows, &sent); err != nil {
		return failed(err)
	}
	stored, err := b.db.Insert(b.ctx, table, sent, actor)
	return b.written(http.StatusCreated, stored, err)
}

func (b *testbed) written(status int, rows []map[string]any, err error) *TestResult {
	if err != nil {
		return failed(err)
	}
	b.settle()
	return &TestResult{Status: status, Rows: rows}
}

func (b *testbed) job(payload json.RawMessage, schedule string) error {
	out, err := b.rt.TestJob(b.ctx, &b.state.project, b.fn, payload, schedule)
	if err == nil && !out.Ok {
		err = errors.New(out.Error)
	}
	b.settle()
	return err
}

// settle runs the on_* hooks of what was written, and of what those write,
// which a server does within a second.
func (b *testbed) settle() {
	for range 5 {
		b.rt.RunAsyncHooks(b.ctx)
	}
}

// watch stops the test when its database grows too large. Checking only
// before a write would miss a statement that writes a lot by itself.
func (b *testbed) watch(stop context.CancelCauseFunc) {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if b.db.Size() > maxTestDatabase {
				stop(errTestDatabase)
			}
		case <-b.ctx.Done():
			return
		}
	}
}

// reserve takes the room a line of text needs in the run's report.
func (b *testbed) reserve(text string) bool {
	return b.room.Add(-int64(len(text)+100)) >= 0
}

// record is Runtime.record for a test: a function's log lines and errors
// become part of the test's output.
func (b *testbed) record(fn models.Function, trigger string, res Result) {
	b.mu.Lock()
	t := b.current
	b.mu.Unlock()
	for _, line := range res.Logs {
		b.log(t, fn.Slug+": "+line)
	}
	if res.Err != nil {
		b.log(t, fmt.Sprintf("%s (%s) error: %v", fn.Slug, trigger, res.Err))
	}
}

func (b *testbed) log(t *T, line string) {
	line = cutMessage(line)
	if !b.reserve(line) {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	t.logs = append(t.logs, line)
}

func (b *testbed) queued(fn models.Function, job models.FunctionJob) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.jobs = append(b.jobs, &tidepool.Job{
		ID: int64(len(b.jobs) + 1), Function: fn.Slug, Payload: job.Payload.V, Attempt: 1, MaxAttempts: jobAttempts, QueuedAt: time.Now(),
	})
}

// TestCall is an outbound request a function made with ctx.Fetch.
type TestCall struct {
	Method  string
	URL     string
	Headers map[string]string
	Body    []byte
}

// JSON decodes the request body into v.
func (c *TestCall) JSON(v any) error { return json.Unmarshal(c.Body, v) }

// Text returns the request body as a string.
func (c *TestCall) Text() string { return string(c.Body) }

// RoundTrip makes the testbed the transport behind ctx.Fetch.
func (b *testbed) RoundTrip(req *http.Request) (*http.Response, error) {
	call := &TestCall{Method: req.Method, URL: req.URL.String(), Headers: map[string]string{}}
	for k := range req.Header {
		call.Headers[k] = req.Header.Get(k)
	}
	if req.Body != nil {
		defer req.Body.Close()
		call.Body, _ = io.ReadAll(req.Body)
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, call)
	var found *fakeFetch
	for i, f := range b.fakes {
		if strings.HasPrefix(call.URL, f.url) && (found == nil || len(f.url) >= len(found.url)) {
			found = &b.fakes[i]
		}
	}
	if found == nil {
		return nil, errors.New("tests can't reach the network: answer this call with t.FakeFetch(url, response)")
	}
	header := http.Header{}
	for k, v := range found.reply.Headers {
		header.Set(k, v)
	}
	return &http.Response{StatusCode: found.reply.Status, Header: header, Body: io.NopCloser(bytes.NewReader(found.reply.Body)), Request: req}, nil
}

// failed gives an error the status the REST API answers it with.
func failed(err error) *TestResult {
	res := &TestResult{Status: http.StatusBadRequest, Error: err.Error()}
	if rejected, ok := tursodb.IsRejected(err); ok {
		res.Status = rejected.Status
	}
	switch {
	case errors.As(err, new(*tursodb.ValidationError)):
		res.Status = http.StatusUnprocessableEntity
	case errors.Is(err, tursodb.ErrNotFound):
		res.Status = http.StatusNotFound
	case strings.Contains(res.Error, "UNIQUE constraint failed"):
		res.Status = http.StatusConflict
	}
	return res
}

// asSent converts what a test writes to what the server decodes from a
// client's JSON, so hooks see the types they see in production.
func asSent(in, out any) error {
	data, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

func plainJSON(v any) (out any, err error) {
	if err, ok := v.(error); ok && err != nil {
		return err.Error(), nil
	}
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return out, dec.Decode(&out)
}

func showJSON(v any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
	return strings.TrimSpace(b.String())
}
