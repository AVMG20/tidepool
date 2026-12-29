package functions

import (
	"bytes"
	"context"
	cryptorand "crypto/rand"
	"encoding/xml"
	"errors"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"io"
	"math/rand"
	randv2 "math/rand/v2"
	"path"
	"reflect"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/traefik/yaegi/interp"

	"app/functions/tidepool"
)

// MaxAlloc is the largest single allocation a function may make: a make,
// strings.Repeat, bytes.Repeat or an array. Larger ones panic, which ends
// the invocation with an error instead of taking the server down (running
// out of memory is fatal in Go).
const MaxAlloc = 64 << 20

// errMemory stops the running functions when the server's heap passes the
// watchdog's threshold.
var errMemory = errors.New("the server is low on memory")

const guardPackage = "tidepoolguard"

// guardSymbols checks allocation sizes for prepare's rewritten make and
// Grow calls.
var guardSymbols = interp.Exports{guardPackage + "/" + guardPackage: {
	"Make": reflect.ValueOf(guardMake),
	"Grow": reflect.ValueOf(guardGrow),
	"Call": reflect.ValueOf(guardCall),
}}

// maxFrames is how deep a function's calls may nest, in Go stack frames: a
// call in a function takes 2 of them, or up to 12 through a func value. Go
// stops the whole server when a stack passes 1 GB, which no recover catches.
const maxFrames = 30_000

// guardCall runs at the start of every func. Walking the stack is slow, so
// it does that for one call in about a thousand.
func guardCall() {
	var pc [1]uintptr
	if rand.Uint32()%1024 == 0 && runtime.Callers(maxFrames, pc[:]) > 0 {
		panic("stack overflow: the function calls itself too deeply")
	}
}

// guardGrow returns n after checking that x.Grow(n), such as
// strings.Builder's and bytes.Buffer's, stays under MaxAlloc.
func guardGrow(n int) int {
	checkSize("Grow", 1, n)
	return n
}

// guardMake returns n after checking that make(T, n) stays under MaxAlloc.
// typed is a nil value of T, which carries the element type.
func guardMake(typed any, n any) int {
	v := reflect.ValueOf(n)
	var size int64
	switch {
	case v.CanInt():
		size = v.Int()
	case v.CanUint():
		if v.Uint() > MaxAlloc {
			allocPanic("make", v.Uint(), 1)
		}
		size = int64(v.Uint())
	default:
		panic(fmt.Sprintf("make: size must be an integer, not %T", n))
	}
	if size < 0 {
		panic(fmt.Sprintf("make: negative size %d", size))
	}
	elem := int64(8)
	if t := reflect.TypeOf(typed); t != nil {
		switch t.Kind() {
		case reflect.Slice, reflect.Chan:
			elem = int64(t.Elem().Size())
		case reflect.Map:
			elem = int64(t.Key().Size() + t.Elem().Size())
		}
	}
	if elem > 0 && size > MaxAlloc/elem {
		allocPanic("make", uint64(size), elem)
	}
	return int(size)
}

func allocPanic(what string, n uint64, elem int64) {
	panic(fmt.Sprintf("%s of %d elements (%d bytes each) is over the %d MiB limit per allocation", what, n, elem, MaxAlloc>>20))
}

// checkSize refuses an allocation of count items of size bytes over MaxAlloc.
func checkSize(what string, size, count int) {
	if count < 0 {
		panic(what + ": negative count")
	}
	if size > 0 && count > MaxAlloc/size {
		panic(fmt.Sprintf("%s would make %d bytes, over the %d MiB limit per allocation", what, uint64(size)*uint64(count), MaxAlloc>>20))
	}
}

// checkReplace checks what replacing up to n (all when negative) of found
// matches inserts.
func checkReplace(what string, found, size, n int) {
	if n >= 0 {
		found = min(found, n)
	}
	checkSize(what, size, found)
}

// guardedStdlib replaces the standard library functions that turn a small
// input into a huge allocation, or that never end on a value holding itself.
func guardedStdlib() interp.Exports {
	return interp.Exports{
		// Not "fmt/fmt", which makes yaegi load its standard library again.
		"fmt/print": {
			"Append":   checkedPrint(fmt.Append),
			"Appendf":  checkedPrint(fmt.Appendf),
			"Appendln": checkedPrint(fmt.Appendln),
			"Errorf":   checkedPrint(fmt.Errorf),
			"Fprint":   checkedPrint(fmt.Fprint),
			"Fprintf":  checkedPrint(fmt.Fprintf),
			"Fprintln": checkedPrint(fmt.Fprintln),
			"Print":    checkedPrint(func(a ...any) (int, error) { return fmt.Fprint(io.Discard, a...) }),
			"Printf":   checkedPrint(func(f string, a ...any) (int, error) { return fmt.Fprintf(io.Discard, f, a...) }),
			"Println":  checkedPrint(func(a ...any) (int, error) { return fmt.Fprintln(io.Discard, a...) }),
			"Sprint":   checkedPrint(fmt.Sprint),
			"Sprintf":  checkedPrint(fmt.Sprintf),
			"Sprintln": checkedPrint(fmt.Sprintln),
		},
		"encoding/xml/xml": {
			"Marshal": reflect.ValueOf(func(v any) ([]byte, error) {
				tidepool.CheckMarshal(v)
				return xml.Marshal(v)
			}),
			"MarshalIndent": reflect.ValueOf(func(v any, prefix, indent string) ([]byte, error) {
				tidepool.CheckMarshal(v)
				return xml.MarshalIndent(v, prefix, indent)
			}),
			"NewEncoder": reflect.ValueOf(func(io.Writer) *xml.Encoder {
				panic("xml.NewEncoder is not allowed in functions: use xml.Marshal")
			}),
		},
		"strings/strings": {
			"Join": reflect.ValueOf(func(elems []string, sep string) string {
				size := 0
				for _, e := range elems {
					size += len(e) + len(sep)
				}
				checkSize("strings.Join", 1, size)
				return strings.Join(elems, sep)
			}),
			"Repeat": reflect.ValueOf(func(s string, count int) string {
				checkSize("strings.Repeat", len(s), count)
				return strings.Repeat(s, count)
			}),
			"Replace": reflect.ValueOf(func(s, old, new string, n int) string {
				checkReplace("strings.Replace", strings.Count(s, old), len(new), n)
				return strings.Replace(s, old, new, n)
			}),
			"ReplaceAll": reflect.ValueOf(func(s, old, new string) string {
				checkReplace("strings.ReplaceAll", strings.Count(s, old), len(new), -1)
				return strings.ReplaceAll(s, old, new)
			}),
		},
		"bytes/bytes": {
			"Join": reflect.ValueOf(func(elems [][]byte, sep []byte) []byte {
				size := 0
				for _, e := range elems {
					size += len(e) + len(sep)
				}
				checkSize("bytes.Join", 1, size)
				return bytes.Join(elems, sep)
			}),
			"Repeat": reflect.ValueOf(func(b []byte, count int) []byte {
				checkSize("bytes.Repeat", len(b), count)
				return bytes.Repeat(b, count)
			}),
			"Replace": reflect.ValueOf(func(s, old, new []byte, n int) []byte {
				checkReplace("bytes.Replace", bytes.Count(s, old), len(new), n)
				return bytes.Replace(s, old, new, n)
			}),
			"ReplaceAll": reflect.ValueOf(func(s, old, new []byte) []byte {
				checkReplace("bytes.ReplaceAll", bytes.Count(s, old), len(new), -1)
				return bytes.ReplaceAll(s, old, new)
			}),
		},
		"math/rand/rand": {
			"Perm": reflect.ValueOf(func(n int) []int {
				checkSize("rand.Perm", 8, n)
				return rand.Perm(n)
			}),
		},
		"math/rand/v2/rand": {
			"Perm": reflect.ValueOf(func(n int) []int {
				checkSize("rand.Perm", 8, n)
				return randv2.Perm(n)
			}),
		},
	}
}

// checkedPrint returns print, a func ending in args ...any, with those args
// checked first.
func checkedPrint(print any) reflect.Value {
	v := reflect.ValueOf(print)
	return reflect.MakeFunc(v.Type(), func(args []reflect.Value) []reflect.Value {
		tidepool.CheckPrint(args[len(args)-1].Interface().([]any)...)
		return v.CallSlice(args)
	})
}

// ownVars gives a program its own copies of the package variables of its
// imports. yaegi binds the server's own, so a function that assigned
// crypto/rand.Reader or io.EOF would change it for the whole server.
func ownVars(imports []string) interp.Exports {
	out := interp.Exports{}
	for key, syms := range symbols {
		if !slices.Contains(imports, path.Dir(key)) {
			continue
		}
		for name, v := range syms {
			if !v.CanAddr() {
				continue
			}
			if out[key] == nil {
				out[key] = map[string]reflect.Value{}
			}
			own := reflect.New(v.Type())
			own.Elem().Set(clone(v))
			out[key][name] = own.Elem()
		}
	}
	return out
}

// clone copies v with everything a function could write through it.
func clone(v reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return v
		}
		out := reflect.New(v.Type().Elem())
		out.Elem().Set(clone(v.Elem()))
		return out
	case reflect.Struct:
		out := reflect.New(v.Type()).Elem()
		out.Set(v)
		for i := range out.NumField() {
			if f := out.Field(i); f.CanSet() {
				f.Set(clone(f))
			}
		}
		return out
	case reflect.Slice:
		out := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		for i := range v.Len() {
			out.Index(i).Set(clone(v.Index(i)))
		}
		return out
	case reflect.Map:
		out := reflect.MakeMapWithSize(v.Type(), v.Len())
		for key, value := range v.Seq2() {
			out.SetMapIndex(key, clone(value))
		}
		return out
	}
	return v
}

// clock hands a program's blocking calls the context of the invocation that
// is running, so time.Sleep ends when the invocation times out.
type clock struct {
	mu  sync.Mutex
	ctx context.Context
}

func (c *clock) set(ctx context.Context) {
	c.mu.Lock()
	c.ctx = ctx
	c.mu.Unlock()
}

func (c *clock) context() context.Context {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx == nil {
		return context.Background()
	}
	return c.ctx
}

// clockReader fails once the running invocation has ended.
type clockReader struct {
	clock *clock
	io.Reader
}

func (r clockReader) Read(p []byte) (int, error) {
	if ctx := r.clock.context(); ctx.Err() != nil {
		return 0, context.Cause(ctx)
	}
	return r.Reader.Read(p)
}

// symbols returns the time and io functions bound to the clock. A sleep cut short
// by the invocation's deadline panics, so no more of the function runs;
// yaegi already stops loops and channel operations of a cancelled run.
// AfterFunc is refused: its func would run after the call, on an
// interpreter that another call may be using.
//
// Reading an endless reader ends with the invocation too: the copies happen
// in compiled code, which yaegi can't stop.
func (c *clock) symbols() interp.Exports {
	own := reflect.New(reflect.TypeFor[io.Reader]())
	own.Elem().Set(reflect.ValueOf(clockReader{c, cryptorand.Reader}))

	return interp.Exports{"crypto/rand/rand": {"Reader": own.Elem()}, "io/io": {
		"Copy": reflect.ValueOf(func(dst io.Writer, src io.Reader) (int64, error) {
			return io.Copy(dst, clockReader{c, src})
		}),
		"CopyBuffer": reflect.ValueOf(func(dst io.Writer, src io.Reader, buf []byte) (int64, error) {
			return io.CopyBuffer(dst, clockReader{c, src}, buf)
		}),
		"CopyN": reflect.ValueOf(func(dst io.Writer, src io.Reader, n int64) (int64, error) {
			return io.CopyN(dst, clockReader{c, src}, n)
		}),
		"ReadAll": reflect.ValueOf(func(r io.Reader) ([]byte, error) {
			return io.ReadAll(clockReader{c, r})
		}),
	}, "time/time": {
		"AfterFunc": reflect.ValueOf(func(time.Duration, func()) *time.Timer {
			panic("time.AfterFunc is not allowed in functions: its func would run after the call ends; use ctx.Queue with a delay")
		}),
		"Sleep": reflect.ValueOf(func(d time.Duration) {
			if d <= 0 {
				return
			}
			ctx := c.context()
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-t.C:
			case <-ctx.Done():
				panic(context.Cause(ctx))
			}
		}),
	}}
}

// guardSource rewrites every make(T, n...) in file into
// make(T, tidepoolguard.Make((T)(nil), n)...) and every x.Grow(n) into
// x.Grow(tidepoolguard.Grow(n)), starts every func with a check of the
// call depth, and returns the edits, plus an error for array types longer than MaxAlloc elements and for a Grow method used any
// other way (as a value, which would skip the check).
func guardSource(fset *token.FileSet, file *ast.File, source string) ([]edit, error) {
	var edits []edit
	var bad error
	text := func(n ast.Node) string {
		return source[fset.Position(n.Pos()).Offset:fset.Position(n.End()).Offset]
	}
	guardBody := func(body *ast.BlockStmt) {
		if body != nil {
			edits = append(edits, edit{at: fset.Position(body.Lbrace).Offset + 1, text: " " + guardPackage + ".Call();"})
		}
	}
	guarded := map[*ast.SelectorExpr]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			if n.Name == guardPackage {
				bad = fmt.Errorf("%s: %s is a reserved name", fset.Position(n.Pos()), guardPackage)
			}
		case *ast.FuncDecl:
			guardBody(n.Body)
		case *ast.FuncLit:
			guardBody(n.Body)
		case *ast.ArrayType:
			if n.Len == nil {
				break
			}
			if v, ok := constInt(n.Len); ok && v > MaxAlloc {
				bad = fmt.Errorf("%s: arrays may hold at most %d elements", fset.Position(n.Pos()), MaxAlloc)
			}
		case *ast.SelectorExpr:
			if n.Sel.Name == "Grow" && !guarded[n] {
				bad = fmt.Errorf("%s: call Grow directly, as x.Grow(n)", fset.Position(n.Sel.Pos()))
			}
		case *ast.CallExpr:
			if sel, ok := n.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Grow" && len(n.Args) == 1 {
				guarded[sel] = true
				edits = append(edits,
					edit{at: fset.Position(n.Args[0].Pos()).Offset, text: guardPackage + ".Grow("},
					edit{at: fset.Position(n.Args[0].End()).Offset, text: ")"})
				break
			}
			id, ok := n.Fun.(*ast.Ident)
			if !ok || id.Name != "make" || len(n.Args) < 2 {
				break
			}
			typ := text(n.Args[0])
			for _, arg := range n.Args[1:] {
				edits = append(edits,
					edit{at: fset.Position(arg.Pos()).Offset, text: guardPackage + ".Make((" + typ + ")(nil), "},
					edit{at: fset.Position(arg.End()).Offset, text: ")"})
			}
		}
		return bad == nil
	})
	if bad != nil || len(edits) == 0 {
		return nil, bad
	}
	// The import goes on the package line, so line numbers stay the same.
	edits = append(edits, edit{at: fset.Position(file.Name.End()).Offset, text: "; import " + guardPackage + " \"" + guardPackage + "\""})
	return edits, nil
}

// constInt evaluates an integer constant expression made of literals.
func constInt(e ast.Expr) (int64, bool) {
	v := constValue(e)
	if v == nil || v.Kind() != constant.Int {
		return 0, false
	}
	if n, exact := constant.Int64Val(v); exact {
		return n, true
	}
	return 1<<63 - 1, true
}

func constValue(e ast.Expr) constant.Value {
	switch e := e.(type) {
	case *ast.BasicLit:
		if e.Kind == token.INT {
			return constant.MakeFromLiteral(e.Value, e.Kind, 0)
		}
	case *ast.ParenExpr:
		return constValue(e.X)
	case *ast.BinaryExpr:
		x, y := constValue(e.X), constValue(e.Y)
		if x == nil || y == nil {
			return nil
		}
		switch e.Op {
		case token.SHL, token.SHR:
			s, ok := constant.Uint64Val(y)
			if !ok || s > 1024 {
				return nil
			}
			return constant.Shift(x, e.Op, uint(s))
		case token.ADD, token.SUB, token.MUL:
			return constant.BinaryOp(x, e.Op, y)
		}
	}
	return nil
}

// edit inserts text at a byte offset of the source.
type edit struct {
	at   int
	text string
}

// The watchdog stops every running function when the heap grows past its
// threshold: their allocations can't be told apart, and a server that runs
// out of memory dies with all of its requests.
type watchdog struct {
	mu        sync.Mutex
	running   map[*context.CancelCauseFunc]struct{}
	watching  bool
	threshold func() uint64
	every     time.Duration
}

func newWatchdog() *watchdog {
	return &watchdog{running: map[*context.CancelCauseFunc]struct{}{}, threshold: heapThreshold, every: 20 * time.Millisecond}
}

// heapThreshold is 80% of the soft memory limit (GOMEMLIMIT), or 2 GiB
// without one.
func heapThreshold() uint64 {
	limit := debug.SetMemoryLimit(-1)
	if limit <= 0 || limit == 1<<63-1 {
		return 2 << 30
	}
	return uint64(limit) / 10 * 8
}

// heapSize is the heap in use, with the garbage not collected yet.
func heapSize() uint64 {
	sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(sample)
	if sample[0].Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return sample[0].Value.Uint64()
}

// track registers a running invocation until the returned func is called.
func (w *watchdog) track(cancel context.CancelCauseFunc) func() {
	key := &cancel
	w.mu.Lock()
	w.running[key] = struct{}{}
	if !w.watching {
		w.watching = true
		go w.watch()
	}
	w.mu.Unlock()
	return func() {
		w.mu.Lock()
		delete(w.running, key)
		w.mu.Unlock()
	}
}

func (w *watchdog) watch() {
	ticker := time.NewTicker(w.every)
	defer ticker.Stop()
	limit := w.threshold()
	for range ticker.C {
		over := heapSize() > limit
		if over {
			// Most of it may be garbage, which Go lets pile up to its own limit.
			runtime.GC()
			over = heapSize() > limit
		}

		w.mu.Lock()
		if over {
			for cancel := range w.running {
				(*cancel)(errMemory)
			}
		}
		if len(w.running) == 0 {
			w.watching = false
			w.mu.Unlock()
			return
		}
		w.mu.Unlock()
	}
}
