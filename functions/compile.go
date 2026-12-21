package functions

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing/fstest"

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
			"Query":         reflect.ValueOf((*tidepool.Query)(nil)),
			"Request":       reflect.ValueOf((*tidepool.Request)(nil)),
			"Response":      reflect.ValueOf((*tidepool.Response)(nil)),
			"User":          reflect.ValueOf((*tidepool.User)(nil)),
			"Where":         reflect.ValueOf((*tidepool.Where)(nil)),
			"Write":         reflect.ValueOf((*tidepool.Write)(nil)),
			"Eq":            reflect.ValueOf(tidepool.Eq),
			"Gt":            reflect.ValueOf(tidepool.Gt),
			"Gte":           reflect.ValueOf(tidepool.Gte),
			"In":            reflect.ValueOf(tidepool.In),
			"Is":            reflect.ValueOf(tidepool.Is),
			"JSON":          reflect.ValueOf(tidepool.JSON),
			"Lt":            reflect.ValueOf(tidepool.Lt),
			"Lte":           reflect.ValueOf(tidepool.Lte),
			"Neq":           reflect.ValueOf(tidepool.Neq),
			"Redirect":      reflect.ValueOf(tidepool.Redirect),
			"Reject":        reflect.ValueOf(tidepool.Reject),
			"Text":          reflect.ValueOf(tidepool.Text),
		},
	}
	for key, syms := range stdlib.Symbols {
		if i := strings.LastIndex(key, "/"); i > 0 && slices.Contains(AllowedImports, key[:i]) {
			out[key] = syms
		}
	}
	return out
}

const (
	entryHandle = "TidepoolHandle"
	entryHook   = "TidepoolHook"
)

// program is one interpreter with a function's source loaded. It runs one
// invocation at a time; slot carries that invocation's arguments and results.
type program struct {
	key    string
	interp *interp.Interpreter
	slot   *slot
	handle bool
	hook   bool
	uses   int
}

type slot struct {
	ctx   *tidepool.Context
	req   *tidepool.Request
	write *tidepool.Write
	value any
	err   error
	done  bool
}

// Check validates source for a function that serves HTTP and/or runs hooks,
// returning a build error with line:column positions.
func Check(source string, http, hooks bool) error {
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
	return nil
}

func compile(source string) (*program, error) {
	source, err := prepare(source)
	if err != nil {
		return nil, err
	}

	s := &slot{}
	i := interp.New(interp.Options{SourcecodeFilesystem: fstest.MapFS{}, Stdout: io.Discard, Stderr: io.Discard, Env: []string{}})
	if err := i.Use(symbols); err != nil {
		return nil, err
	}
	err = i.Use(interp.Exports{"tidepoolcall/tidepoolcall": {
		"Context":     reflect.ValueOf(func() *tidepool.Context { return s.ctx }),
		"Request":     reflect.ValueOf(func() *tidepool.Request { return s.req }),
		"Write":       reflect.ValueOf(func() *tidepool.Write { return s.write }),
		"Return":      reflect.ValueOf(func(v any, err error) { s.value, s.err, s.done = v, err, true }),
		"ReturnError": reflect.ValueOf(func(err error) { s.err, s.done = err, true }),
	}})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), HookTimeout)
	defer cancel()
	if _, err := i.EvalWithContext(ctx, source); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("loading the function took longer than %s: move slow work out of package-level variables", HookTimeout)
		}
		return nil, buildError(err)
	}

	p := &program{interp: i, slot: s}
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
	if p.handle || p.hook {
		if _, err := i.Eval(helper); err != nil {
			return nil, fmt.Errorf("preparing the function: %w", err)
		}
	}
	return p, nil
}

// prepare enforces the sandbox before yaegi sees the code (package main,
// allowed imports only, no goroutines, which could outlive the call) and
// works around a yaegi bug: assigning an arithmetic or unary expression to
// an element of a compiled map, such as w.New["total"] = price * qty,
// silently ends the function. Parenthesizing the expression avoids it, and
// keeps line and column numbers stable for build errors.
func prepare(source string) (string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", source, parser.SkipObjectResolution)
	if err != nil {
		return "", err
	}
	if file.Name.Name != "main" {
		return "", fmt.Errorf("%s: the package must be main", fset.Position(file.Name.Pos()))
	}
	for _, imp := range file.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		if path != "tidepool" && !slices.Contains(AllowedImports, path) {
			return "", fmt.Errorf("%s: import %q is not allowed (allowed: tidepool, %s)", fset.Position(imp.Pos()), path, strings.Join(AllowedImports, ", "))
		}
	}

	var bad error
	var wrap []ast.Expr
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
					wrap = append(wrap, n.Rhs[i])
				}
			}
		}
		return bad == nil
	})
	if bad != nil {
		return "", bad
	}

	out := []byte(source)
	for i := len(wrap) - 1; i >= 0; i-- {
		start, end := fset.Position(wrap[i].Pos()).Offset, fset.Position(wrap[i].End()).Offset
		out = slices.Concat(out[:start], []byte("("), out[start:end], []byte(")"), out[end:])
	}
	return string(out), nil
}

func buildError(err error) error {
	var p interp.Panic
	if errors.As(err, &p) {
		return fmt.Errorf("panic while loading: %v", p.Value)
	}
	return err
}

// call runs entry with the slot filled. ok is false when the interpreter
// must not be reused (it timed out or panicked).
func (p *program) call(ctx context.Context, entry string, c *tidepool.Context, req *tidepool.Request, w *tidepool.Write) (value any, err error, ok bool) {
	*p.slot = slot{ctx: c, req: req, write: w}
	p.uses++

	_, evalErr := p.interp.EvalWithContext(ctx, entry+"()")
	value, err, done := p.slot.value, p.slot.err, p.slot.done
	*p.slot = slot{}

	if evalErr != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err(), false
		}
		var panicked interp.Panic
		if errors.As(evalErr, &panicked) {
			return nil, fmt.Errorf("panic: %v", panicked.Value), false
		}
		return nil, evalErr, false
	}
	if !done {
		return nil, errors.New("the function stopped before returning (an interpreter error); simplify the statement that runs last, or log steps with ctx.Log to find it"), false
	}
	return value, err, true
}
