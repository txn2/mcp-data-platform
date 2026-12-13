// Package scriptprofile counts the interpreter steps each function of a
// managed script spends (#3010), for run_draft and test: a run stopped at its
// step limit, or a library function that passes its tests and runs out of
// steps on real data, is answered with the functions that spent them.
//
// It is attached only to a draft or a test, never to a scheduled or event run,
// because it is asked at every interpreter step (scriptguard.Meter.ObserveSteps):
// each step is counted to the function executing it, so a function's steps are
// its own, not those of the functions it calls.
//
// A call is counted when a step runs deeper in the stack than the step before,
// or at the same depth in another function. A function a built-in calls again
// and again with no step of its caller in between (sorted's key=, for one) is
// counted once for each run of that built-in.
package scriptprofile

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"go.starlark.net/starlark"
)

// TopN is how many functions a report lists.
const TopN = 10

// toplevel is the name the interpreter gives a module's own code.
const toplevel = "<toplevel>"

// localKey is the thread-local key a profile is attached under.
const localKey = "scriptprofile.profile"

// Function is one function's share of a run's steps.
type Function struct {
	// Name is the function's name; a module's own code is <toplevel>.
	Name string `json:"function"`
	// File is the loaded library the function is defined in, empty for one
	// of the script's own.
	File  string `json:"file,omitempty"`
	Line  int    `json:"line"`
	Calls uint64 `json:"calls"`
	Steps uint64 `json:"steps"`
}

// key is one def, whichever closure of it ran.
type key struct {
	file string
	line int32
	col  int32
	name string
}

type entry struct {
	key   key
	calls uint64
	steps uint64
}

// Profile counts the steps and calls of each function of one or more
// executions of a source.
type Profile struct {
	// main is the script's own file name; a function defined in another
	// file is a loaded library's.
	main string
	// Skip leaves a function out of the report, as a test leaves out the
	// tests themselves; nil skips none.
	Skip  func(f Function) bool
	byKey map[key]*entry
	// The function the last step ran in, its entry and the stack depth.
	last      *starlark.Function
	lastEntry *entry
	depth     int
}

// New is an empty profile of the script named main.
func New(main string) *Profile {
	return &Profile{main: main, byKey: map[key]*entry{}}
}

// Attach makes p the profile Of reads on thread.
func Attach(thread *starlark.Thread, p *Profile) {
	if thread != nil && p != nil {
		thread.SetLocal(localKey, p)
	}
}

// Of is the profile attached to thread, nil for none.
func Of(thread *starlark.Thread) *Profile {
	if thread == nil {
		return nil
	}
	p, _ := thread.Local(localKey).(*Profile)
	return p
}

// Begin starts counting a new execution, on a thread of its own.
func (p *Profile) Begin() {
	p.last, p.lastEntry, p.depth = nil, nil, 0
}

// Step counts the step thread is about to run to the function running it.
func (p *Profile) Step(thread *starlark.Thread) {
	depth := thread.CallStackDepth()
	if depth == 0 {
		return
	}
	fn, ok := thread.DebugFrame(0).Callable().(*starlark.Function)
	if !ok {
		return
	}
	e := p.lastEntry
	if fn != p.last {
		e = p.entryOf(fn)
		p.last, p.lastEntry = fn, e
		if depth >= p.depth {
			e.calls++
		}
	} else if depth > p.depth {
		e.calls++
	}
	p.depth = depth
	e.steps++
}

// Discount takes n steps off the function that called the built-in thread is
// running, as statement coverage takes off the steps of the call it inserts
// before each statement, so a test reports what the function spends
// uninstrumented.
func (p *Profile) Discount(thread *starlark.Thread, n uint64) {
	if thread.CallStackDepth() < 2 {
		return
	}
	fn, ok := thread.DebugFrame(1).Callable().(*starlark.Function)
	if !ok {
		return
	}
	e := p.entryOf(fn)
	e.steps -= min(n, e.steps)
}

func (p *Profile) entryOf(fn *starlark.Function) *entry {
	pos := fn.Position()
	k := key{file: pos.Filename(), line: pos.Line, col: pos.Col, name: fn.Name()}
	e := p.byKey[k]
	if e == nil {
		e = &entry{key: k}
		p.byKey[k] = e
	}
	return e
}

// Top is the n functions that spent the most steps, most first: never nil
// for a profile, and nil for no profile.
func (p *Profile) Top(n int) []Function {
	if p == nil {
		return nil
	}
	all := make([]Function, 0, len(p.byKey))
	for _, e := range p.byKey {
		f := Function{Name: e.key.name, Line: int(e.key.line), Calls: e.calls, Steps: e.steps}
		if e.key.file != p.main {
			f.File = e.key.file
		}
		if e.steps == 0 || (p.Skip != nil && p.Skip(f)) {
			continue
		}
		all = append(all, f)
	}
	slices.SortFunc(all, func(a, b Function) int {
		if c := cmp.Compare(b.Steps, a.Steps); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return cmp.Compare(a.File, b.File)
	})
	return all[:min(n, len(all))]
}

// Summary names the functions that spent the most steps in one sentence, for
// the failure of a run stopped at its step limit; empty for none.
func Summary(top []Function) string {
	if len(top) == 0 {
		return ""
	}
	parts := make([]string, 0, len(top))
	for _, f := range top {
		name := f.Name
		if f.File != "" {
			name = f.File + ":" + name
		}
		parts = append(parts, fmt.Sprintf("%s (%d steps, %d calls)", name, f.Steps, f.Calls))
	}
	return "the functions that spent the most steps: " + strings.Join(parts, ", ")
}

// IsToplevel reports a module's own code rather than a function.
func IsToplevel(f Function) bool { return f.Name == toplevel }

// Spent is the clause a run stopped at its step limit adds to its failure
// (#3010), " the functions that spent the most steps: ...;", or empty for no
// profile or no function.
func (p *Profile) Spent() string {
	if s := Summary(p.Top(TopN)); s != "" {
		return " " + s + ";"
	}
	return ""
}
