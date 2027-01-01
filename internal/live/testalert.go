package live

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"time"
)

// answersWithin is how long the replicas have to say which computers a test alert
// was sent to. How many replicas there are is not known, so it is always waited for.
var answersWithin = time.Second

// ErrTesting refuses a second test of a person while the first one runs, and
// ErrNotHeard says that this replica does not hear the others, so that nothing can
// be said of the open apps.
var (
	ErrTesting  = errors.New("a test alert is being sent")
	ErrNotHeard = errors.New("live updates are interrupted")
)

// test is a test alert somebody waits for.
type test struct {
	person string
	heard  bool
	by     []string
}

// TestAlert sends an alert to every open desktop app of a person, on any replica,
// and names the computers it was sent to, each once.
func (h *Hub) TestAlert(ctx context.Context, person string) ([]string, error) {
	id := rand.Text()
	t := &test{person: person}
	h.mu.Lock()
	for _, other := range h.tests {
		if other.person == person {
			h.mu.Unlock()
			return nil, ErrTesting
		}
	}
	h.tests[id] = t
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.tests, id)
		h.mu.Unlock()
	}()
	if err := h.tell(ctx, change{To: person, Test: id}); err != nil {
		return nil, err
	}
	select {
	case <-time.After(answersWithin):
	case <-ctx.Done():
		return nil, fmt.Errorf("waiting for the open apps: %w", ctx.Err())
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !t.heard {
		return nil, ErrNotHeard
	}
	slices.Sort(t.by)
	return slices.Compact(t.by), nil
}

// askTest hands a test to the open apps of its person. The caller holds mu.
func (h *Hub) askTest(c change) {
	if t := h.tests[c.Test]; t != nil {
		t.heard = true
	}
	for _, s := range of(h.streams, c.To) {
		if s.app {
			s.testAsked(c.Test)
		}
	}
}

// heard notes the computer that a test was sent to. The caller holds mu.
func (h *Hub) heard(c change) {
	if t := h.tests[c.Heard]; t != nil && c.By != "" {
		t.by = append(t.by, c.By)
	}
}
