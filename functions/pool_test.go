package functions

import (
	"testing"
	"time"

	"app/tursodb"
)

// load runs n overlapping calls of source and returns their interpreters.
func load(t *testing.T, rt *Runtime, source string, n int) []*program {
	t.Helper()
	var progs []*program
	for range n {
		prog, err := rt.acquire("one", source)
		if err != nil {
			t.Fatal(err)
		}
		progs = append(progs, prog)
	}
	return progs
}

func releaseAll(rt *Runtime, progs []*program) {
	for _, prog := range progs {
		rt.release(prog, true)
	}
}

func idle(rt *Runtime, source string) int {
	if p := rt.pools[programKey("one", source)]; p != nil {
		return len(p.idle)
	}
	return 0
}

func TestIdleInterpretersAreDropped(t *testing.T) {
	rt := NewRuntime(tursodb.NewManager(t.TempDir()), nil)
	source := handler("return 1, nil")
	releaseAll(rt, load(t, rt, source, 3))
	now := time.Now()

	for _, step := range []struct {
		after time.Duration
		want  int
	}{{time.Minute, 3}, {3 * time.Minute, 1}, {29 * time.Minute, 1}, {31 * time.Minute, 0}} {
		rt.Prune(now.Add(step.after))
		if got := idle(rt, source); got != step.want {
			t.Errorf("after %s: want %d interpreters, got %d", step.after, step.want, got)
		}
	}
	if len(rt.pools) != 0 {
		t.Errorf("want no pools left, got %d", len(rt.pools))
	}
}

func TestARunningInterpreterIsReusedAfterPruning(t *testing.T) {
	rt := NewRuntime(tursodb.NewManager(t.TempDir()), nil)
	source := handler("return 1, nil")
	running := load(t, rt, source, 1)
	rt.Prune(time.Now().Add(time.Hour))
	releaseAll(rt, running)
	if again := load(t, rt, source, 1); again[0] != running[0] {
		t.Error("want the interpreter that was running, got a new one")
	}
}

func TestAReplacedSourceIsDropped(t *testing.T) {
	rt := NewRuntime(tursodb.NewManager(t.TempDir()), nil)
	old, other := handler("return 1, nil"), handler("return 2, nil")
	releaseAll(rt, load(t, rt, other, 1))
	progs := load(t, rt, old, 2)
	rt.release(progs[0], true)

	rt.retire("one", old)
	rt.release(progs[1], true)
	if got := idle(rt, old); got != 0 {
		t.Errorf("want no interpreters of the old source, got %d", got)
	}
	if got := idle(rt, other); got != 1 {
		t.Errorf("want the other function to stay loaded, got %d", got)
	}
}
