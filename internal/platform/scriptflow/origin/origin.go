// Package origin is where the values of a script came from, as the flow of the
// script is worked out (scriptflow).
package origin

import "maps"

// Set is where a value came from: each origin (a step "op:<n>",
// "param:<name>", or "state") mapped to the pure user functions the value
// passed through on its way from there. The set of functions is never changed
// once it is in the map, so copies share it.
type Set map[string]map[string]bool

// One is a value that came from one place, unchanged.
func One(id string) Set { return Set{id: map[string]bool{}} }

// Add merges o into t.
func (t Set) Add(o Set) {
	for k, fns := range o {
		cur, ok := t[k]
		switch {
		case !ok:
			t[k] = fns
		case !holdsAll(cur, fns):
			both := maps.Clone(cur)
			maps.Copy(both, fns)
			t[k] = both
		}
	}
}

func holdsAll(set, of map[string]bool) bool {
	for fn := range of {
		if !set[fn] {
			return false
		}
	}
	return true
}

// Clone is a copy that Add does not change.
func (t Set) Clone() Set {
	c := make(Set, len(t))
	maps.Copy(c, t)
	return c
}

// Via is t after passing through the pure function fn.
func (t Set) Via(fn string) Set {
	c := Set{}
	for k, fns := range t {
		n := map[string]bool{fn: true}
		for f := range fns {
			n[f] = true
		}
		c[k] = n
	}
	return c
}

// Env maps a variable to the origins of its value.
type Env map[string]Set

// Clone is a copy of every variable's origins.
func (e Env) Clone() Env {
	c := Env{}
	for k, v := range e {
		c[k] = v.Clone()
	}
	return c
}

// Merge adds o's origins into e, for the join after a branch.
func (e Env) Merge(o Env) {
	for k, v := range o {
		if cur, ok := e[k]; ok {
			cur.Add(v)
		} else {
			e[k] = v.Clone()
		}
	}
}
