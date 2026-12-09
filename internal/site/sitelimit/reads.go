package sitelimit

import (
	"context"
	"fmt"
	"sync"
)

// Reads bounds the stored files read at once, in all and for any one site. A
// read past either waits its turn: without a bound, one site's readers open
// more connections than are kept, and opening them takes the processor from
// everything else the replica does.
type Reads struct {
	all  chan struct{}
	each int

	mu sync.Mutex
	by map[string]*queue
}

// queue is one site's reads, held while any is waiting or being made.
type queue struct {
	slots chan struct{}
	users int
}

// NewReads takes at most total reads at once, and each for any one site.
func NewReads(total, each int) *Reads {
	return &Reads{all: make(chan struct{}, total), each: each, by: map[string]*queue{}}
}

// Wait waits for a site's turn to read. The read is ended with done.
func (r *Reads) Wait(ctx context.Context, site string) (done func(), err error) {
	q := r.join(site)
	// The site's own turn comes first, so one waiting on its site holds no
	// place another site could use.
	if err := enter(ctx, q.slots); err != nil {
		r.leave(site, q)
		return nil, err
	}
	if err := enter(ctx, r.all); err != nil {
		<-q.slots
		r.leave(site, q)
		return nil, err
	}
	return func() {
		<-r.all
		<-q.slots
		r.leave(site, q)
	}, nil
}

func enter(ctx context.Context, slots chan struct{}) error {
	select {
	case slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("waiting to read a file: %w", ctx.Err())
	}
}

func (r *Reads) join(site string) *queue {
	r.mu.Lock()
	defer r.mu.Unlock()
	q := r.by[site]
	if q == nil {
		q = &queue{slots: make(chan struct{}, r.each)}
		r.by[site] = q
	}
	q.users++
	return q
}

func (r *Reads) leave(site string, q *queue) {
	r.mu.Lock()
	defer r.mu.Unlock()
	q.users--
	if q.users == 0 {
		delete(r.by, site)
	}
}
