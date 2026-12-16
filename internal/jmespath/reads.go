package jmespath

import (
	"context"
	"slices"
	"sync"
)

// Reads is what the field steps of one or more runs read from objects (#3090):
// each name, whether any object it was read from held it, and some of the
// objects that did not, so a caller can name the keys they have. It holds the
// objects, never a copy of a value, and is safe for runs one after another
// from more than one goroutine.
type Reads struct {
	mu     sync.Mutex
	fields map[string]*fieldReads
	order  []string
}

// sampledObjects is how many objects a name missing from them is kept with.
const sampledObjects = 8

type fieldReads struct {
	held    bool
	samples []map[string]any
}

// Missing is a name no object it was read from held, with the keys of the
// objects it was read from (a sample of them, in key order, each once).
type Missing struct {
	Name string
	Keys []string
}

// SearchReads is Search that records each field it reads from an object in
// reads.
func (e *Expression) SearchReads(ctx context.Context, data any, limits Limits, reads *Reads) (result any, size int64, err error) {
	return e.runOn(&run{ctx: ctx, limits: withDefaults(limits), reads: reads}, data)
}

// saw records that name was read from obj.
func (rd *Reads) saw(name string, obj map[string]any) {
	rd.mu.Lock()
	defer rd.mu.Unlock()
	if rd.fields == nil {
		rd.fields = map[string]*fieldReads{}
	}
	f, ok := rd.fields[name]
	if !ok {
		f = &fieldReads{}
		rd.fields[name] = f
		rd.order = append(rd.order, name)
	}
	if f.held {
		return
	}
	if _, held := obj[name]; held {
		f.held, f.samples = true, nil
		return
	}
	if len(f.samples) < sampledObjects {
		f.samples = append(f.samples, obj)
	}
}

// Missing is every name read only from objects that did not hold it, in the
// order each was first read; empty when there is none, or nothing recorded.
func (rd *Reads) Missing() []Missing {
	if rd == nil {
		return []Missing{}
	}
	rd.mu.Lock()
	defer rd.mu.Unlock()
	out := []Missing{}
	for _, name := range rd.order {
		f := rd.fields[name]
		if f.held {
			continue
		}
		out = append(out, Missing{Name: name, Keys: keysOf(f.samples)})
	}
	return out
}

// keysOf is the keys of objects, each once, in order.
func keysOf(objects []map[string]any) []string {
	seen := map[string]bool{}
	keys := []string{}
	for _, obj := range objects {
		for k := range obj {
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
	}
	slices.Sort(keys)
	return keys
}
