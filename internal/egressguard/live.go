package egressguard

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
)

// Live is a transport whose guard admits the private ranges allow returns
// at each request, rebuilt only when they change: a setting an administrator
// saves at run time applies to the next request. field names the setting in
// the refusal a malformed range gives.
func Live(allow func() []string, field string) http.RoundTripper {
	return &liveTransport{allow: allow, field: field}
}

type liveTransport struct {
	allow func() []string
	field string
	mu    sync.Mutex
	key   string
	rt    http.RoundTripper
	err   error
}

// RoundTrip sends r through the guard for the ranges allowed now.
func (t *liveTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	rt, err := t.current()
	if err != nil {
		return nil, err
	}
	return rt.RoundTrip(r) //nolint:wrapcheck // the guard's refusal names the address
}

func (t *liveTransport) current() (http.RoundTripper, error) {
	var cidrs []string
	if t.allow != nil {
		cidrs = slices.Clone(t.allow())
	}
	slices.Sort(cidrs)
	key := strings.Join(cidrs, ",")
	t.mu.Lock()
	defer t.mu.Unlock()
	if (t.rt != nil || t.err != nil) && key == t.key {
		return t.rt, t.err
	}
	g, err := New(cidrs)
	t.key = key
	if err != nil {
		t.rt, t.err = nil, fmt.Errorf("allowed ranges %s: %w", t.field, err)
		return nil, t.err
	}
	t.rt, t.err = g.Transport(), nil
	return t.rt, nil
}
