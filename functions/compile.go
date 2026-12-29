package functions

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing/fstest"
	"time"

	"github.com/traefik/yaegi/interp"
	"github.com/traefik/yaegi/stdlib"

	"app/functions/tidepool"
)

// AllowedImports are the packages a function may import besides "tidepool".
var AllowedImports = []string{
	"bytes", "cmp", "crypto/aes", "crypto/cipher", "crypto/ed25519", "crypto/hmac", "crypto/md5",
	"crypto/rand", "crypto/sha1", "crypto/sha256", "crypto/sha512", "crypto/subtle",
	"encoding/base32", "encoding/base64", "encoding/binary", "encoding/csv", "encoding/hex",
	"encoding/json", "encoding/xml", "errors", "fmt", "hash", "hash/crc32", "hash/fnv", "html",
	"io", "maps", "math", "math/big", "math/bits", "math/rand", "math/rand/v2", "net/url",
	"regexp", "slices", "sort", "strconv", "strings", "time", "unicode", "unicode/utf16", "unicode/utf8",
}

var symbols = sandboxSymbols()

func sandboxSymbols() interp.Exports {
	out := interp.Exports{
		"tidepool/tidepool": {
			"Cond":          reflect.ValueOf((*tidepool.Cond)(nil)),
			"Context":       reflect.ValueOf((*tidepool.Context)(nil)),
			"DB":            reflect.ValueOf((*tidepool.DB)(nil)),
			"Error":         reflect.ValueOf((*tidepool.Error)(nil)),
			"FetchResponse": reflect.ValueOf((*tidepool.FetchResponse)(nil)),
			"Job":           reflect.ValueOf((*tidepool.Job)(nil)),
			"Query":         reflect.ValueOf((*tidepool.Query)(nil)),
			"Request":       reflect.ValueOf((*tidepool.Request)(nil)),
			"Response":      reflect.ValueOf((*tidepool.Response)(nil)),
			"User":          reflect.ValueOf((*tidepool.User)(nil)),
			"Where":         reflect.ValueOf((*tidepool.Where)(nil)),
			"Write":         reflect.ValueOf((*tidepool.Write)(nil)),
			"CheckPassword": reflect.ValueOf(tidepool.CheckPassword),
			"Eq":            reflect.ValueOf(tidepool.Eq),
			"Equal":         reflect.ValueOf(tidepool.Equal),
			"HMAC":          reflect.ValueOf(tidepool.HMAC),
			"Hash":          reflect.ValueOf(tidepool.Hash),
			"HashPassword":  reflect.ValueOf(tidepool.HashPassword),
			"Gt":            reflect.ValueOf(tidepool.Gt),
			"Gte":           reflect.ValueOf(tidepool.Gte),
			"In":            reflect.ValueOf(tidepool.In),
			"Is":            reflect.ValueOf(tidepool.Is),
			"JSON":          reflect.ValueOf(tidepool.JSON),
			"Lt":            reflect.ValueOf(tidepool.Lt),
			"Lte":           reflect.ValueOf(tidepool.Lte),
			"Neq":           reflect.ValueOf(tidepool.Neq),
			"RandomToken":   reflect.ValueOf(tidepool.RandomToken),
			"Redirect":      reflect.ValueOf(tidepool.Redirect),
			"Reject":        reflect.ValueOf(tidepool.Reject),
			"Text":          reflect.ValueOf(tidepool.Text),
			"UUID":          reflect.ValueOf(tidepool.UUID),

			// For a function's tests.
			"T":          reflect.ValueOf((*T)(nil)),
			"TestCall":   reflect.ValueOf((*TestCall)(nil)),
			"TestClient": reflect.ValueOf((*TestClient)(nil)),
			"TestResult": reflect.ValueOf((*TestResult)(nil)),
		},
	}
	for key, syms := range stdlib.Symbols {
		if i := strings.LastIndex(key, "/"); i > 0 && slices.Contains(AllowedImports, key[:i]) {
			out[key] = syms
		}
	}
	maps.Copy(out, guardSymbols)
	return out
}

const (
	entryHandle = "TidepoolHandle"
	entryHook   = "TidepoolHook"
	entryJob    = "TidepoolJob"
	entryTest   = "Tidepool"
)

// program is one interpreter with a function's source loaded. It runs one
// invocation at a time; slot carries that invocation's arguments and results.
type program struct {
	pool     *pool
	source   string // as prepared
	interp   *interp.Interpreter
	slot     *slot
	clock    *clock
	handle   bool
	hook     bool
	job      bool
	uses     int
	released time.Time
}

type slot struct {
	ctx   *tidepool.Context
	req   *tidepool.Request
	write *tidepool.Write
	job   *tidepool.Job
	test  *T
	value any
	err   error
	done  bool
}

// Check validates source for a function that serves HTTP, runs hooks and/or
// runs jobs (it has schedules), returning a build error with line:column
// positions.
func Check(source string, http, hooks, jobs bool) error {
	p, err := compile(source)
	if err != nil {
		return err
	}
	if http && !p.handle {
		return errors.New("an HTTP function needs func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error); set http to false for a function that only runs hooks")
	}
	if hooks && !p.hook {
		return errors.New("a function with hooks needs func Hook(ctx *tidepool.Context, w *tidepool.Write) error; remove its hooks for an HTTP-only function")
	}
	if jobs && !p.job {
		return errors.New("a function with schedules needs func Job(ctx *tidepool.Context, job *tidepool.Job) error; each firing queues a job for it")
	}
	return nil
}

// compile loads source. imports are the packages that code loaded into the
// program later (its tests) needs besides the source's own.
func compile(source string, imports ...string) (*program, error) {
	source, own, err := prepare(source)
	if err != nil {
		return nil, err
	}
	imports = append(imports, own...)

	s := &slot{}
	clk := &clock{}
	i := interp.New(interp.Options{SourcecodeFilesystem: fstest.MapFS{}, Stdout: io.Discard, Stderr: io.Discard, Env: []string{}})
	for _, exports := range []interp.Exports{symbols, ownVars(imports), guardedStdlib(), clk.symbols()} {
		if err := i.Use(exports); err != nil {
			return nil, err
		}
	}
	err = i.Use(interp.Exports{"tidepoolcall/tidepoolcall": {
		"Context":     reflect.ValueOf(func() *tidepool.Context { return s.ctx }),
		"Request":     reflect.ValueOf(func() *tidepool.Request { return s.req }),
		"Write":       reflect.ValueOf(func() *tidepool.Write { return s.write }),
		"Job":         reflect.ValueOf(func() *tidepool.Job { return s.job }),
		"Return":      reflect.ValueOf(func(v any, err error) { s.value, s.err, s.done = v, err, true }),
		"ReturnError": reflect.ValueOf(func(err error) { s.err, s.done = err, true }),
		"Test":        reflect.ValueOf(func(fn func(*T)) { s.test.do(fn); s.done = true }),
	}})
	if err != nil {
		return nil, err
	}
	p := &program{source: source, interp: i, slot: s, clock: clk}
	if err := p.load(source); err != nil {
		return nil, err
	}

	helper := "package main\n\nimport \"tidepoolcall\"\n\n"
	if v, err := i.Eval("main.Handle"); err == nil {
		if _, ok := v.Interface().(func(*tidepool.Context, *tidepool.Request) (any, error)); !ok {
			return nil, fmt.Errorf("Handle must be func(ctx *tidepool.Context, req *tidepool.Request) (any, error), not %s", v.Type())
		}
		p.handle = true
		helper += "func " + entryHandle + "() { tidepoolcall.Return(Handle(tidepoolcall.Context(), tidepoolcall.Request())) }\n"
	}
	if v, err := i.Eval("main.Hook"); err == nil {
		if _, ok := v.Interface().(func(*tidepool.Context, *tidepool.Write) error); !ok {
			return nil, fmt.Errorf("Hook must be func(ctx *tidepool.Context, w *tidepool.Write) error, not %s", v.Type())
		}
		p.hook = true
		helper += "func " + entryHook + "() { tidepoolcall.ReturnError(Hook(tidepoolcall.Context(), tidepoolcall.Write())) }\n"
	}
	if v, err := i.Eval("main.Job"); err == nil {
		if _, ok := v.Interface().(func(*tidepool.Context, *tidepool.Job) error); !ok {
			return nil, fmt.Errorf("Job must be func(ctx *tidepool.Context, job *tidepool.Job) error, not %s", v.Type())
		}
		p.job = true
		helper += "func " + entryJob + "() { tidepoolcall.ReturnError(Job(tidepoolcall.Context(), tidepoolcall.Job())) }\n"
	}
	if p.handle || p.hook || p.job {
		if _, err := i.Eval(helper); err != nil {
			return nil, fmt.Errorf("preparing the function: %w", err)
		}
	}
	return p, nil
}

// load evaluates prepared source, which also runs its package-level code.
func (p *program) load(source string) error {
	ctx, cancel := context.WithTimeout(context.Background(), HookTimeout)
	defer cancel()
	p.clock.set(ctx)
	if _, err := p.interp.EvalWithContext(ctx, source); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("loading the function took longer than %s: move slow work out of package-level variables", HookTimeout)
		}
		return buildError(err)
	}
	return nil
}

// prepare enforces the sandbox before yaegi sees the code (package main,
// allowed imports only, no goroutines, which could outlive the call, and
// make sizes checked against MaxAlloc, see guardSource) and works around a
// yaegi bug: assigning an arithmetic or unary expression to
// an element of a compiled map, such as w.New["total"] = price * qty,
// silently ends the function. Parenthesizing the expression avoids it, and
// keeps line and column numbers stable for build errors.
func prepare(source string) (out string, imports []string, err error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", source, parser.SkipObjectResolution)
	if err != nil {
		return "", nil, err
	}
	if file.Name.Name != "main" {
		return "", nil, fmt.Errorf("%s: the package must be main", fset.Position(file.Name.Pos()))
	}
	for _, imp := range file.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		imports = append(imports, path)
		if path != "tidepool" && !slices.Contains(AllowedImports, path) {
			return "", nil, fmt.Errorf("%s: import %q is not allowed (allowed: tidepool, %s)", fset.Position(imp.Pos()), path, strings.Join(AllowedImports, ", "))
		}
	}

	var bad error
	var edits []edit
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.GoStmt:
			if bad == nil {
				bad = fmt.Errorf("%s: go statements are not allowed in functions", fset.Position(n.Pos()))
			}
		case *ast.AssignStmt:
			if len(n.Lhs) != len(n.Rhs) {
				break
			}
			for i, lhs := range n.Lhs {
				if _, ok := lhs.(*ast.IndexExpr); !ok {
					continue
				}
				switch n.Rhs[i].(type) {
				case *ast.BinaryExpr, *ast.UnaryExpr:
					edits = append(edits,
						edit{at: fset.Position(n.Rhs[i].Pos()).Offset, text: "("},
						edit{at: fset.Position(n.Rhs[i].End()).Offset, text: ")"})
				}
			}
		}
		return bad == nil
	})
	if bad != nil {
		return "", nil, bad
	}
	guards, err := guardSource(fset, file, source)
	if err != nil {
		return "", nil, err
	}
	edits = append(edits, guards...)

	return applyEdits(source, edits), imports, nil
}

// applyEdits applies from the end, so earlier offsets stay valid.
func applyEdits(source string, edits []edit) string {
	slices.SortStableFunc(edits, func(a, b edit) int { return cmp.Compare(b.at, a.at) })
	for _, e := range edits {
		source = source[:e.at] + e.text + source[e.at:]
	}
	return source
}

func buildError(err error) error {
	var p interp.Panic
	if errors.As(err, &p) {
		return fmt.Errorf("panic while loading: %v", p.Value)
	}
	return err
}

// call runs entry with in's arguments. ok is false when the interpreter
// must not be reused (it timed out or panicked).
func (p *program) call(ctx context.Context, entry string, in slot) (value any, err error, ok bool) {
	*p.slot = in
	p.clock.set(ctx)
	p.uses++

	_, evalErr := p.interp.EvalWithContext(ctx, entry+"()")
	if evalErr != nil && ctx.Err() != nil {
		// The interpreter may still be unwinding, so leave the slot alone:
		// the program is not reused.
		return nil, ctx.Err(), false
	}
	value, err, done := p.slot.value, p.slot.err, p.slot.done
	*p.slot = slot{}

	if evalErr != nil {
		var panicked interp.Panic
		if errors.As(evalErr, &panicked) {
			return nil, fmt.Errorf("panic: %s", tidepool.PanicText(panicked.Value)), false
		}
		return nil, evalErr, false
	}
	if !done {
		return nil, errors.New("the function stopped before returning (an interpreter error); simplify the statement that runs last, or log steps with ctx.Log to find it"), false
	}
	return value, err, true
}
