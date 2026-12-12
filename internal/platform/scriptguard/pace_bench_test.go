package scriptguard

import (
	"testing"

	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

const benchLoop = `
def work(n):
    total = 0
    for i in range(n):
        for j in range(n):
            total += i * j
    return total

work(300)
`

// BenchmarkPaceSteps is an ordinary run's pace: a memory checkpoint every
// CheckpointEvery steps and nothing between (#3010 keeps it so).
func BenchmarkPaceSteps(b *testing.B) {
	for range b.N {
		th := &starlark.Thread{Name: "b"}
		m := NewMeter(1 << 30)
		Attach(th, m)
		m.PaceSteps(th, 1<<40, func(th *starlark.Thread) { th.Cancel("over") })
		if _, err := starlark.ExecFileOptions(&syntax.FileOptions{}, th, "b", benchLoop, nil); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkPaceStepsObserved is a draft's or a test's pace: the observer asked
// at every step (#3010).
func BenchmarkPaceStepsObserved(b *testing.B) {
	for range b.N {
		th := &starlark.Thread{Name: "b"}
		m := NewMeter(1 << 30)
		Attach(th, m)
		n := 0
		m.ObserveSteps(func(*starlark.Thread) { n++ })
		m.PaceSteps(th, 1<<40, func(th *starlark.Thread) { th.Cancel("over") })
		if _, err := starlark.ExecFileOptions(&syntax.FileOptions{}, th, "b", benchLoop, nil); err != nil {
			b.Fatal(err)
		}
	}
}
