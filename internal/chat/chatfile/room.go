package chatfile

import (
	"context"
	"fmt"
	"sync"

	"golang.org/x/sync/semaphore"
)

// Room bounds how much of files is held in memory at one time, in bytes, by everybody
// and by each person: whose connection is slow keeps nobody else from their files.
type Room struct {
	all  *semaphore.Weighted
	each int64
	mu   sync.Mutex
	of   map[string]*share
}

// share is the part of the room that one person has.
type share struct {
	*semaphore.Weighted
	// users is how many of their files are in it, or wait for it.
	users int
}

// NewRoom is a room for all bytes, each of them for one person.
func NewRoom(all, each int64) *Room {
	return &Room{all: semaphore.NewWeighted(all), each: each, of: map[string]*share{}}
}

// Enter waits until there is room for size bytes of who. One that is larger than what
// a person has takes all of that.
func (r *Room) Enter(ctx context.Context, who string, size int64) (leave func(), err error) {
	size = min(max(size, 1), r.each)
	r.mu.Lock()
	own := r.of[who]
	if own == nil {
		own = &share{Weighted: semaphore.NewWeighted(r.each)}
		r.of[who] = own
	}
	own.users++
	r.mu.Unlock()
	gone := func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		own.users--
		if own.users == 0 {
			delete(r.of, who)
		}
	}
	if err := own.Acquire(ctx, size); err != nil {
		gone()
		return nil, fmt.Errorf("waiting for the files before it: %w", err)
	}
	if err := r.all.Acquire(ctx, size); err != nil {
		own.Release(size)
		gone()
		return nil, fmt.Errorf("waiting for the files of others: %w", err)
	}
	return func() {
		r.all.Release(size)
		own.Release(size)
		gone()
	}, nil
}
