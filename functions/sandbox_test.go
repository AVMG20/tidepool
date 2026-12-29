package functions

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"
	"unicode"

	"app/functions/tidepool"
	"app/tursodb"
)

func handler(body string, imports ...string) string {
	src := "package main\n\nimport (\n\t\"tidepool\"\n"
	for _, imp := range imports {
		src += "\t\"" + imp + "\"\n"
	}
	return src + ")\n\nfunc Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {\n" + body + "\n}\n"
}

func run(t *testing.T, source string, timeout time.Duration) (any, error, time.Duration) {
	t.Helper()
	p, err := compile(source)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	start := time.Now()
	value, err, _ := p.call(ctx, entryHandle, slot{ctx: tidepool.NewContext(tidepool.Options{Ctx: ctx}), req: &tidepool.Request{}})
	return value, err, time.Since(start)
}

// settle waits for the goroutines of stopped functions to finish.
func settle(t *testing.T, baseline int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > baseline {
		if time.Now().After(deadline) {
			buf := make([]byte, 1<<16)
			t.Fatalf("%d goroutines left over (baseline %d):\n%s", runtime.NumGoroutine(), baseline, buf[:runtime.Stack(buf, true)])
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestASleepingFunctionStopsAtItsTimeout(t *testing.T) {
	baseline := runtime.NumGoroutine()
	cases := map[string]string{
		"sleep":       `time.Sleep(time.Hour); return "woke", nil`,
		"sleep loop":  `for { time.Sleep(time.Millisecond) }`,
		"after":       `<-time.After(time.Hour); return "woke", nil`,
		"timer":       `t := time.NewTimer(time.Hour); <-t.C; return "woke", nil`,
		"select":      `select { case <-time.After(time.Hour): }; return "woke", nil`,
		"recovered":   `defer func() { recover() }(); time.Sleep(time.Hour); return "woke", nil`,
		"short sleep": `time.Sleep(time.Millisecond); time.Sleep(time.Hour); return nil, nil`,
	}
	for name, body := range cases {
		value, err, took := run(t, handler(body, "time"), 100*time.Millisecond)
		if !errors.Is(err, context.DeadlineExceeded) || value != nil {
			t.Errorf("%s: want a timeout, got %v, %v", name, value, err)
		}
		if took > time.Second {
			t.Errorf("%s: took %s to stop", name, took)
		}
	}
	settle(t, baseline)
}

func TestAnInfiniteLoopIsStopped(t *testing.T) {
	baseline := runtime.NumGoroutine()
	for _, body := range []string{`for {}`, `n := 0; for { n++ }`, `for { _ = strings.Repeat("x", 10) }`} {
		_, err, took := run(t, handler(body, "strings"), 100*time.Millisecond)
		if !errors.Is(err, context.DeadlineExceeded) || took > time.Second {
			t.Errorf("%s: got %v after %s", body, err, took)
		}
	}
	settle(t, baseline)
}

func TestHugeAllocationsFailInsteadOfCrashing(t *testing.T) {
	cases := map[string]string{
		"make":               `b := make([]byte, 1<<40); return len(b), nil`,
		"make cap":           `b := make([]byte, 0, 1<<40); return len(b), nil`,
		"make int64":         `n := int64(1) << 40; b := make([]int64, n); return len(b), nil`,
		"make elements":      `b := make([]int64, 10<<20); return len(b), nil`,
		"make map":           `m := make(map[int]string, 1<<40); return len(m), nil`,
		"repeat":             `return len(strings.Repeat("x", 1<<40)), nil`,
		"bytes repeat":       `return len(bytes.Repeat([]byte("xy"), 1<<40)), nil`,
		"join":               `return len(strings.Join(make([]string, 1<<20), strings.Repeat("x", 1<<20))), nil`,
		"replace matches":    `s := strings.Repeat("x", 1<<20); return len(strings.ReplaceAll(s, "x", s)), nil`,
		"perm":               `return len(rand.Perm(1 << 30)), nil`,
		"replace":            `s := strings.Repeat("x", 1<<20); return len(strings.ReplaceAll(s, "", strings.Repeat("y", 1<<10))), nil`,
		"in a func":          `return grow(1 << 40), nil }; func grow(n int) int { return len(make([]string, n))`,
		"builder grow":       `var b strings.Builder; b.Grow(1 << 38); return b.Len(), nil`,
		"buffer grow":        `var b bytes.Buffer; b.Grow(1 << 38); return b.Len(), nil`,
		"grow via interface": `var g interface{ Grow(int) } = new(strings.Builder); g.Grow(1 << 38); return nil, nil`,
	}
	for name, body := range cases {
		_, err, _ := run(t, handler(body, "strings", "bytes", "math/rand"), 5*time.Second)
		if err == nil || !strings.Contains(err.Error(), "MiB limit") {
			t.Errorf("%s: want an allocation error, got %v", name, err)
		}
	}

	value, err, _ := run(t, handler(`b := make([]byte, 3, 10); m := make(map[string]int, 4); m["a"] = len(b); return len(strings.Repeat("ab", 3)) + m["a"] + cap(make(chan int, 2)), nil`, "strings"), time.Second)
	if err != nil || value != 11 {
		t.Fatalf("small allocations should work, got %v, %v", value, err)
	}

	value, err, _ = run(t, handler(`var b strings.Builder; b.Grow(64); b.WriteString("ok"); return b.String(), nil`, "strings"), time.Second)
	if err != nil || value != "ok" {
		t.Fatalf("a small Grow should work, got %v, %v", value, err)
	}
	for _, body := range []string{
		`var b strings.Builder; grow := b.Grow; grow(1 << 38); return nil, nil`,
		`var b strings.Builder; (*strings.Builder).Grow(&b, 1 << 38); return nil, nil`,
	} {
		if err := Check(handler(body, "strings"), true, false, false); err == nil || !strings.Contains(err.Error(), "call Grow directly") {
			t.Errorf("want a build error for Grow used as a value in %q, got %v", body, err)
		}
	}

	if err := Check(handler(`var a [1 << 40]byte; return len(a), nil`), true, false, false); err == nil || !strings.Contains(err.Error(), "arrays may hold") {
		t.Fatalf("want a build error for a huge array, got %v", err)
	}
	if err := Check("package main\n\nimport \"tidepool\"\n\nfunc Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {\n\tb := make([]int, 2)\n\treturn b, undefined\n}\n", true, false, false); err == nil || !strings.HasPrefix(err.Error(), "7:12") {
		t.Fatalf("guarding make must keep build error positions, got %v", err)
	}
}

func TestTheWatchdogStopsFunctionsWhenMemoryRunsLow(t *testing.T) {
	w := newWatchdog()
	w.every = time.Millisecond
	w.threshold = func() uint64 { return 0 }

	ctx, cancel := context.WithCancelCause(context.Background())
	done := w.track(cancel)
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("the watchdog did not stop the function")
	}
	if !errors.Is(context.Cause(ctx), errMemory) {
		t.Fatalf("want errMemory, got %v", context.Cause(ctx))
	}
	done()

	deadline := time.Now().Add(time.Second)
	for {
		w.mu.Lock()
		watching := w.watching
		w.mu.Unlock()
		if !watching {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the watchdog should stop once no function runs")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestTheWatchdogIgnoresGarbage(t *testing.T) {
	runtime.GC()
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	limit := heapSize() + 32<<20
	for range 64 {
		_ = bytes.Clone(make([]byte, 1<<20))
	}
	if heapSize() <= limit {
		t.Fatal("the garbage should be over the limit")
	}

	w := newWatchdog()
	w.every = time.Millisecond
	w.threshold = func() uint64 { return limit }
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	defer w.track(cancel)()
	select {
	case <-ctx.Done():
		t.Fatal("the watchdog stopped a function because of garbage")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestTimersCannotRunCodeAfterTheCall(t *testing.T) {
	_, err, _ := run(t, handler(`time.AfterFunc(time.Millisecond, func() {}); return nil, nil`, "time"), time.Second)
	if err == nil || !strings.Contains(err.Error(), "time.AfterFunc is not allowed") {
		t.Fatalf("want AfterFunc refused, got %v", err)
	}
}

func TestReadingAnEndlessReaderStopsAtTheTimeout(t *testing.T) {
	baseline := runtime.NumGoroutine()
	for _, body := range []string{
		`io.Copy(io.Discard, rand.Reader); return nil, nil`,
		`io.CopyN(io.Discard, mathrand.New(mathrand.NewSource(1)), 1<<60); return nil, nil`,
		`new(bytes.Buffer).ReadFrom(rand.Reader); return nil, nil`,
		`io.ReadAll(zeros{}); return nil, nil }; type zeros struct{}; func (zeros) Read(p []byte) (int, error) { return 1, nil`,
	} {
		source := strings.Replace(handler(body, "io", "bytes", "crypto/rand", "math/rand"), `"math/rand"`, `mathrand "math/rand"`, 1)
		if _, err, _ := run(t, source, 50*time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: want a timeout, got %v", body, err)
		}
	}
	settle(t, baseline)
}

func TestFunctionsCannotChangeTheServersPackageVariables(t *testing.T) {
	eof, reader, encoding, han := io.EOF, rand.Reader, *base64.StdEncoding, unicode.Han.R16[0]
	defer func() { io.EOF, rand.Reader, *base64.StdEncoding, unicode.Han.R16[0] = eof, reader, encoding, han }()

	value, err, _ := run(t, handler(`
	io.EOF = nil
	rand.Reader = nil
	*base64.StdEncoding = *base64.URLEncoding
	unicode.Han.R16[0].Lo = 0
	delete(unicode.Scripts, "Han")
	return base64.StdEncoding.EncodeToString([]byte{255, 255}), nil`, "io", "crypto/rand", "encoding/base64", "unicode"), time.Second)
	if err != nil || value != "__8=" {
		t.Fatalf("a function may change its own copies, got %v, %v", value, err)
	}
	if io.EOF != eof || rand.Reader != reader || *base64.StdEncoding != encoding || unicode.Han.R16[0] != han || unicode.Scripts["Han"] == nil {
		t.Fatal("the function changed the server's package variables")
	}

	value, err, _ = run(t, handler(`
	_, err := io.ReadFull(rand.Reader, make([]byte, 8))
	_, eof := strings.NewReader("").ReadByte()
	return fmt.Sprintln(err, eof == io.EOF, unicode.Is(unicode.Han, '世'), time.Unix(0, 0).In(time.UTC).Format(time.RFC3339)), nil`,
		"fmt", "io", "crypto/rand", "strings", "time", "unicode"), time.Second)
	if err != nil || value != "<nil> true true 1970-01-01T00:00:00Z\n" {
		t.Fatalf("the copies should work like the originals, got %v, %v", value, err)
	}
}

// Both would overflow the Go stack, which ends the server.
func TestEndlessRecursionAndSelfHoldingValuesPanic(t *testing.T) {
	rec := "\nfunc rec(n int) int { return 1 + rec(n+1) }"
	for name, tc := range map[string]struct{ source, want string }{
		"recursion": {handler("return rec(1), nil") + rec, "stack overflow"},
		"closure":   {handler("var f func(n int) int; f = func(n int) int { return f(n) + 1 }; return f(1), nil"), "stack overflow"},
		"print":     {handler("m := map[string]any{}; m[\"m\"] = m; return fmt.Sprint(m), nil", "fmt"), "holds itself"},
		"println":   {handler("m := []any{nil}; m[0] = m; fmt.Println(m); return nil, nil", "fmt"), "holds itself"},
		"log":       {handler("m := []any{nil}; m[0] = m; ctx.Log(m); return nil, nil"), "holds itself"},
		"panic":     {handler("m := []any{nil}; m[0] = m; panic(m)"), "too large to print"},
		"xml":       {handler("m := []any{nil}; m[0] = m; return xml.Marshal(m)", "encoding/xml"), "holds itself"},
	} {
		if _, err, _ := run(t, tc.source, HTTPTimeout); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want %q, got %v", name, tc.want, err)
		}
	}

	deep := "\nfunc sum(n int) int { if n == 0 { return 0 }; return n + sum(n-1) }"
	if v, err, _ := run(t, handler("return fmt.Sprintf(\"%d %v\", sum(5000), []any{map[string]any{\"a\": 1}}), nil", "fmt")+deep, HTTPTimeout); v != "12502500 [map[a:1]]" {
		t.Errorf("got %v (%v)", v, err)
	}
}

func TestAProjectRunsItsTestsOneRunAtATime(t *testing.T) {
	rt := NewRuntime(tursodb.NewManager(t.TempDir()), nil)
	done, err := rt.testSlot(t.Context(), "one")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if _, err := rt.testSlot(ctx, "one"); err == nil {
		t.Error("a second run of the project should wait")
	}
	other, err := rt.testSlot(t.Context(), "two")
	if err != nil {
		t.Fatalf("another project should have its turn: %v", err)
	}
	other()
	done()
	if done, err = rt.testSlot(t.Context(), "one"); err != nil {
		t.Fatal(err)
	}
	done()
}
