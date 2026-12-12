package project

import (
	"context"
	"sync"
)

// readMemo holds what one read of a project has already worked out, so a
// value several steps of the read need is read once per request (#3000):
// the reader's connections, each project the reader opens. It lives only as
// long as the request's context, and it is installed on reads alone: a
// write reads afresh.
type readMemo struct {
	mu     sync.Mutex
	values map[string]*memoEntry
}

type memoEntry struct {
	once sync.Once
	v    any
}

type memoKey struct{}

// WithReadMemo marks ctx as one read, whose steps share what Remember holds.
// A context already marked keeps its memo.
func WithReadMemo(ctx context.Context) context.Context {
	if _, ok := ctx.Value(memoKey{}).(*readMemo); ok {
		return ctx
	}
	return context.WithValue(ctx, memoKey{}, &readMemo{values: map[string]*memoEntry{}})
}

// Remember is the value read computes for key, computed once per read
// marked by WithReadMemo and shared by every step of it, including steps
// running at the same time; outside a marked read it is computed each call.
// A key names everything the value depends on that the read does not fix.
func Remember[T any](ctx context.Context, key string, read func() T) T {
	m, ok := ctx.Value(memoKey{}).(*readMemo)
	if !ok {
		return read()
	}
	m.mu.Lock()
	e, ok := m.values[key]
	if !ok {
		e = &memoEntry{}
		m.values[key] = e
	}
	m.mu.Unlock()
	e.once.Do(func() { e.v = read() })
	v, _ := e.v.(T)
	return v
}
