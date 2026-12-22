package functions

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"app/activity"
	"app/functions/tidepool"
	"app/models"
	"app/tursodb"
)

const (
	TestTimeout = 10 * time.Second
	// TestRunTimeout is for all tests of a run together, after TestRunWait at
	// most for other runs to finish.
	TestRunTimeout = 45 * time.Second
	TestRunWait    = 10 * time.Second

	maxTestRuns     = 4
	maxTestDatabase = 64 << 20
	maxTestReport   = 256 << 10
)

var (
	errNotRun       = fmt.Errorf("not run: a test run may take %s", TestRunTimeout)
	errTestDatabase = fmt.Errorf("a test's database may take at most %d MiB", maxTestDatabase>>20)
)

var testPattern = regexp.MustCompile(`^Test($|[^a-z])`)

// TestReport is the outcome of a function's tests. Error is set when they,
// or the function, don't build.
type TestReport struct {
	Function   string     `json:"function"`
	OK         bool       `json:"ok"`
	Passed     int        `json:"passed"`
	Failed     int        `json:"failed"`
	Error      string     `json:"error,omitempty"`
	Tests      []TestCase `json:"tests"`
	DurationMS float64    `json:"duration_ms"`
}

// TestCase is one test, or one t.Run case of it ("TestName/case").
type TestCase struct {
	Name       string        `json:"name"`
	OK         bool          `json:"ok"`
	Failures   []TestFailure `json:"failures"`
	Logs       []string      `json:"logs"`
	DurationMS float64       `json:"duration_ms"`
}

// TestFailure is a failed check at a line of the tests' source.
type TestFailure struct {
	Line    int    `json:"line,omitempty"`
	Message string `json:"message"`
}

// TestsFailedError refuses to deploy a function whose tests fail.
type TestsFailedError struct {
	Report TestReport
}

func (e *TestsFailedError) Error() string {
	r := e.Report
	if r.Error != "" {
		return "nothing was deployed, " + r.Error
	}
	var b strings.Builder
	fmt.Fprintf(&b, "nothing was deployed, %d of %d tests failed:", r.Failed, r.Failed+r.Passed)
	for _, c := range r.Tests {
		for _, f := range c.Failures {
			b.WriteString("\n" + c.Name)
			if f.Line > 0 {
				fmt.Fprintf(&b, ", line %d", f.Line)
			}
			b.WriteString(": " + f.Message)
		}
		if !c.OK {
			for _, line := range c.Logs {
				b.WriteString("\n  " + line)
			}
		}
	}
	return b.String()
}

// RunTests runs the tests of fns, which may be unsaved versions of the
// project's functions, and returns a report for each function that has any.
// only names a single test ("" for all). Every test gets a new database
// with the project's schema and none of its data.
func (rt *Runtime) RunTests(ctx context.Context, project *models.Project, fns []models.Function, only string) ([]TestReport, error) {
	reports := []TestReport{}
	missing := fmt.Errorf("%w: there is no test named %q", tursodb.ErrNotFound, only)
	if !slices.ContainsFunc(fns, func(fn models.Function) bool { return fn.Tests != "" }) {
		if only != "" {
			return nil, missing
		}
		return reports, nil
	}
	done, err := rt.testSlot(ctx, project.Ref)
	if err != nil {
		return nil, err
	}
	defer done()
	ctx, cancel := context.WithTimeout(ctx, TestRunTimeout)
	defer cancel()

	dir, err := os.MkdirTemp("", "tidepool-tests-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	pdb, err := rt.turso.Open(ctx, project.Ref)
	if err != nil {
		return nil, err
	}
	blank := filepath.Join(dir, "blank.db")
	if err := pdb.Blank(ctx, blank); err != nil {
		return nil, err
	}
	saved, err := List(ctx, project)
	if err != nil {
		return nil, err
	}

	run := testRun{rt: rt, project: *project, functions: saved, dir: dir, blank: blank}
	run.room.Store(maxTestReport)
	for _, fn := range fns {
		if fn.Tests == "" {
			continue
		}
		report := run.function(ctx, fn, only)
		if only == "" || report.Error != "" || len(report.Tests) > 0 {
			reports = append(reports, report)
		}
	}
	if only != "" && len(reports) == 0 {
		return nil, missing
	}
	return reports, nil
}

// testSlot waits for a turn to run tests: one run at a time per project, so
// a project can't keep the others from theirs.
func (rt *Runtime) testSlot(ctx context.Context, ref string) (done func(), err error) {
	rt.mu.Lock()
	own := rt.testingIn[ref]
	if own == nil {
		own = make(chan struct{}, 1)
		rt.testingIn[ref] = own
	}
	rt.mu.Unlock()

	wait := time.After(TestRunWait)
	for i, slots := range []chan struct{}{own, rt.testing} {
		select {
		case slots <- struct{}{}:
			continue
		case <-wait:
			err = &tursodb.RejectedError{Status: http.StatusServiceUnavailable, Message: "other tests are still running: try again in a minute"}
		case <-ctx.Done():
			err = ctx.Err()
		}
		if i > 0 {
			<-own
		}
		return nil, err
	}
	return func() { <-rt.testing; <-own }, nil
}

type testRun struct {
	rt        *Runtime
	project   models.Project
	functions []models.Function
	dir       string
	blank     string
	room      atomic.Int64
}

func (r *testRun) function(ctx context.Context, fn models.Function, only string) TestReport {
	start := time.Now()
	report := TestReport{Function: fn.Slug, Tests: []TestCase{}}
	if ctx.Err() != nil {
		report.Error = errNotRun.Error()
		return report
	}
	if fn.BuildError != nil {
		report.Error = "the function does not build: " + *fn.BuildError
		return report
	}
	names, tests, err := parseTests(fn.Tests)
	if err == nil {
		if _, err = compileTests(fn.Source, tests, names); err != nil {
			// Marking lines shifts columns, and fails where t is shadowed.
			tests = fn.Tests
			_, err = compileTests(fn.Source, tests, names)
		}
	}
	if err != nil {
		report.Error = "the tests do not build: " + err.Error()
		return report
	}

	for _, name := range names {
		if only != "" && name != only {
			continue
		}
		cases, err := r.test(ctx, fn, tests, names, name)
		if err != nil {
			cases = append(cases, TestCase{Name: name, Failures: []TestFailure{{Message: err.Error()}}, Logs: []string{}})
		}
		report.Tests = append(report.Tests, cases...)
	}
	for _, c := range report.Tests {
		if c.OK {
			report.Passed++
		} else {
			report.Failed++
		}
	}
	report.OK = report.Failed == 0
	report.DurationMS = ms(time.Since(start))
	return report
}

// test runs one test in a world of its own: a fresh copy of the blank
// database, and a runtime with the project's functions but none of its
// secrets.
func (r *testRun) test(ctx context.Context, fn models.Function, tests string, names []string, name string) ([]TestCase, error) {
	if ctx.Err() != nil {
		return nil, errNotRun
	}
	run := ctx
	ctx, cancel := context.WithTimeout(ctx, TestTimeout)
	defer cancel()
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	defer r.rt.watchdog.track(stop)()

	dir, err := os.MkdirTemp(r.dir, "")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	turso := tursodb.NewManager(dir)
	defer turso.Close()
	data, err := os.ReadFile(r.blank)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(turso.Path(r.project.Ref), data, 0o600); err != nil {
		return nil, err
	}
	db, err := turso.Open(ctx, r.project.Ref)
	if err != nil {
		return nil, err
	}

	fn.Enabled = true
	others := slices.DeleteFunc(slices.Clone(r.functions), func(f models.Function) bool { return f.ID == fn.ID })
	state := &projectState{project: r.project, functions: append(others, fn), secrets: map[string]string{}}
	slices.SortFunc(state.functions, func(a, b models.Function) int { return cmp.Compare(a.Slug, b.Slug) })

	bed := &testbed{ctx: ctx, db: db, state: state, fn: fn, service: tidepool.User{Role: models.RoleService}, room: &r.room}
	bed.rt = NewRuntime(turso, &http.Client{Transport: bed})
	bed.rt.AppKey = "tests"
	bed.rt.watchdog = r.rt.watchdog
	bed.rt.testbed = bed
	bed.rt.projects[r.project.Ref] = state
	turso.OnWrite(bed.rt.Write)
	turso.OnRead(bed.rt.Read)

	prog, err := compileTests(fn.Source, tests, names)
	if err != nil {
		return nil, err
	}
	go bed.watch(stop)
	_, err, _ = prog.call(ctx, entryTest+name, slot{test: bed.test(name)})
	switch cause := context.Cause(ctx); {
	case cause == nil:
	case errors.Is(cause, errMemory):
		err = errors.New("stopped because the server is low on memory")
	case errors.Is(cause, errTestDatabase):
		err = cause
	case run.Err() != nil:
		err = fmt.Errorf("stopped: a test run may take %s", TestRunTimeout)
	default:
		err = fmt.Errorf("the test took longer than %s", TestTimeout)
	}
	return bed.results(err), nil
}

// results lists the cases that ran. err is what stopped the test: it fails
// the case that was running, the last one that didn't finish.
func (b *testbed) results(err error) []TestCase {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err != nil {
		stopped := b.cases[0]
		for _, t := range b.cases {
			if !t.finished {
				stopped = t
			}
		}
		stopped.failed(err.Error())
	}
	var out []TestCase
	for _, t := range b.cases {
		out = append(out, TestCase{
			Name:       t.name,
			OK:         len(t.failures) == 0,
			Failures:   append([]TestFailure{}, t.failures...),
			Logs:       append([]string{}, t.logs...),
			DurationMS: ms(cmp.Or(t.duration, time.Since(t.start))),
		})
	}
	return out
}

// compileTests loads a function's tests next to its source, so they can
// call its unexported funcs too. The function under test runs separately,
// as it does in production.
func compileTests(source, tests string, names []string) (*program, error) {
	tests, imports, err := prepare(tests)
	if err != nil {
		return nil, err
	}
	p, err := compile(source, imports...)
	if err != nil {
		return nil, err
	}
	tests, err = shareImports(p.source, tests)
	if err != nil {
		return nil, err
	}
	if err := p.load(tests); err != nil {
		return nil, err
	}
	helper := "package main\n\nimport testcall \"tidepoolcall\"\n\n"
	for _, name := range names {
		helper += "func " + entryTest + name + "() { testcall.Test(" + name + ") }\n"
	}
	if err := p.load(helper); err != nil {
		return nil, fmt.Errorf("preparing the tests: %w", err)
	}
	return p, nil
}

// shareImports blanks the imports of tests that source has too: yaegi sees
// both as one file, and refuses to import a package twice.
func shareImports(source, tests string) (string, error) {
	imported := map[string]string{}
	for _, spec := range importsOf(source) {
		name, path := importName(spec)
		imported[name] = path
	}
	for _, spec := range slices.Backward(importsOf(tests)) {
		name, path := importName(spec)
		switch imported[name] {
		case path:
			tests = tests[:spec.Pos()-1] + "_ " + tests[spec.Path.Pos()-1:]
		case "":
		default:
			return "", fmt.Errorf("the function imports %q as %s: give %q another name in the tests, such as import %s2 %[3]q", imported[name], name, path, name)
		}
	}
	return tests, nil
}

func importsOf(source string) []*ast.ImportSpec {
	file, err := parser.ParseFile(token.NewFileSet(), "", source, parser.ImportsOnly)
	if err != nil {
		return nil
	}
	return file.Imports
}

// importName returns the name an import has in the source, and its path.
func importName(spec *ast.ImportSpec) (name, importPath string) {
	importPath, _ = strconv.Unquote(spec.Path.Value)
	if spec.Name != nil {
		return spec.Name.Name, importPath
	}
	return path.Base(strings.TrimSuffix(importPath, "/v2")), importPath
}

// parseTests returns the names of the tests in source, in order, and source
// with t.At(line) added to the calls on each func's *tidepool.T.
func parseTests(source string) (names []string, marked string, err error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", source, parser.SkipObjectResolution)
	if err != nil {
		return nil, "", err
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || !testPattern.MatchString(fn.Name.Name) {
			continue
		}
		if len(testParams(fn.Type)) != 1 || fn.Type.Params.NumFields() != 1 || fn.Type.Results != nil {
			return nil, "", fmt.Errorf("%s: %s must be func(t *tidepool.T)", fset.Position(fn.Pos()), fn.Name.Name)
		}
		names = append(names, fn.Name.Name)
	}
	if len(names) == 0 {
		return nil, "", errors.New("there are no tests: write them as func TestName(t *tidepool.T)")
	}

	var params map[string]bool
	var edits []edit
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			params = map[string]bool{}
		case *ast.FuncType:
			for _, name := range testParams(n) {
				params[name] = true
			}
		case *ast.CallExpr:
			sel, ok := n.Fun.(*ast.SelectorExpr)
			if !ok {
				break
			}
			if t, ok := sel.X.(*ast.Ident); ok && params[t.Name] {
				edits = append(edits, edit{at: fset.Position(t.End()).Offset, text: ".At(" + strconv.Itoa(fset.Position(t.Pos()).Line) + ")"})
			}
		}
		return true
	})
	return names, applyEdits(source, edits), nil
}

// testParams returns the names of the parameters of type *tidepool.T.
func testParams(fn *ast.FuncType) []string {
	var out []string
	for _, field := range fn.Params.List {
		ptr, ok := field.Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		sel, ok := ptr.X.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "T" {
			continue
		}
		if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "tidepool" {
			for _, name := range field.Names {
				out = append(out, name.Name)
			}
		}
	}
	return out
}

func cutMessage(s string) string { return activity.Truncate(s, maxLogMessage) }
