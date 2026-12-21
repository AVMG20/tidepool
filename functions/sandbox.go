package functions

import (
	"bytes"
	"context"
	cryptorand "crypto/rand"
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
	"runtime/debug"
	"runtime/metrics"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/traefik/yaegi/interp"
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
}}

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
// input into a huge allocation.
func guardedStdlib() interp.Exports {
	return interp.Exports{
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
// x.Grow(tidepoolguard.Grow(n)), and returns the edits, plus an error for
// array types longer than MaxAlloc elements and for a Grow method used any
// other way (as a value, which would skip the check).
func guardSource(fset *token.FileSet, file *ast.File, source string) ([]edit, error) {
	var edits []edit
	var bad error
	text := func(n ast.Node) string {
		return source[fset.Position(n.Pos()).Offset:fset.Position(n.End()).Offset]
	}
	guarded := map[*ast.SelectorExpr]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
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
	sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	ticker := time.NewTicker(w.every)
	defer ticker.Stop()
	limit := w.threshold()
	for range ticker.C {
		metrics.Read(sample)
		over := sample[0].Value.Kind() == metrics.KindUint64 && sample[0].Value.Uint64() > limit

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
