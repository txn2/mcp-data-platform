package sitecache

import (
	"sync"
	"time"
)

const (
	// confirmFor is how long a confirmation that nothing changed is trusted.
	confirmFor = 2 * time.Second
	// grace is how long after a change the value held before it still answers
	// while it is read again, so a visitor does not wait for the read.
	grace = 500 * time.Millisecond
)

// Changes is what this replica knows of changes to what it holds: a count
// that moves when something changed, and when it was last confirmed that it
// had seen every change. A nil one knows nothing, and what is held lasts its
// time to live alone.
type Changes struct {
	// Now is the clock; nil is time.Now.
	Now func() time.Time

	mu        sync.Mutex
	gen       uint64
	changedAt time.Time
	confirmed time.Time
}

func (c *Changes) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Changed records that something changed.
func (c *Changes) Changed() {
	at := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	c.changedAt = at
}

// Confirm records that every change committed before at has been seen.
func (c *Changes) Confirm(at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if at.After(c.confirmed) {
		c.confirmed = at
	}
}

// Generation is the count now, read before what it will be held against.
func (c *Changes) Generation() uint64 {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gen
}

// State is how far a value read at a generation can be relied on.
type State int

// The states a value can be in.
const (
	// Expired must be read again before it answers.
	Expired State = iota
	// Stale answers while it is read again.
	Stale
	// Current answers.
	Current
)

// StateOf is the state of a value read at generation gen, starting at at, that
// lasts ttl with nothing known of changes; and when it was last known to hold.
func (c *Changes) StateOf(gen uint64, at, now time.Time, ttl time.Duration) (state State, known time.Time) {
	if now.Sub(at) < ttl && c == nil {
		return Current, at
	}
	if c == nil {
		return Expired, at
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen == c.gen {
		if c.confirmed.After(at) {
			known = c.confirmed
		} else {
			known = at
		}
		if now.Sub(c.confirmed) < confirmFor || now.Sub(at) < ttl {
			return Current, known
		}
		return Expired, known
	}
	if gen+1 == c.gen && now.Sub(c.changedAt) < grace {
		return Stale, at
	}
	return Expired, at
}
