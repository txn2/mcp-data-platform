package knowledge

import (
	"context"
	"crypto/sha256"
	"slices"
	"sync"
	"time"
)

const (
	// recallFor is how long the vector of a query is used again: long enough to
	// look through the types of a result one after another.
	recallFor = 10 * time.Minute
	// recallMost is how many are kept, the oldest leaving first. One is about
	// 3 KB.
	recallMost = 500
)

// recall keeps the vectors of the last queries, so a search for the same words
// does not wait for the embedding server again (#3716): selecting one type of a
// result is a new search. A vector says nothing of who asked, and what each
// caller may see is decided by the sources on every search.
//
// It is in memory alone, keyed by a digest of the words and the model, and a
// query that is being embedded is embedded once however many searches ask.
type recall struct {
	mu   sync.Mutex
	kept map[recallKey]*recalled
	// now is time.Now; a test sets its own.
	now func() time.Time
}

type recallKey [sha256.Size]byte

// recalled is one query's vector: done is closed once vec is known, and vec is
// nil when the server did not answer.
type recalled struct {
	done chan struct{}
	vec  []float32
	at   time.Time
}

// vector is the vector of text by model, kept or from embed, nil when there is
// none by the end of ctx. One that embed could not give is not kept.
func (r *recall) vector(ctx context.Context, model, text string, embed func(context.Context) []float32) []float32 {
	key := recallKey(sha256.Sum256([]byte(model + "\x00" + text)))
	for ctx.Err() == nil {
		held, mine := r.claim(key)
		if mine {
			return r.fill(ctx, key, held, embed)
		}
		if vec := held.wait(ctx); vec != nil {
			return slices.Clone(vec)
		}
		// Whoever asked first gave up. This search may have time left of its own.
	}
	return nil
}

// wait is the vector once it is known, nil when ctx ends first or there is none.
func (h *recalled) wait(ctx context.Context) []float32 {
	select {
	case <-h.done:
		return h.vec
	case <-ctx.Done():
		return nil
	}
}

// claim is what is kept under key, or a new entry that is the caller's to fill.
func (r *recall) claim(key recallKey) (held *recalled, mine bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock()
	if held = r.kept[key]; held != nil && now.Sub(held.at) < recallFor {
		return held, false
	}
	if r.kept == nil {
		r.kept = map[recallKey]*recalled{}
	}
	delete(r.kept, key)
	r.makeRoom(now)
	held = &recalled{done: make(chan struct{}), at: now}
	r.kept[key] = held
	return held, true
}

// fill asks embed for the vector of a claimed entry. Its waiters are released
// whatever embed does, a panic included.
func (r *recall) fill(ctx context.Context, key recallKey, held *recalled, embed func(context.Context) []float32) []float32 {
	var vec []float32
	defer func() {
		r.mu.Lock()
		held.vec, held.at = vec, r.clock()
		if vec == nil && r.kept[key] == held {
			delete(r.kept, key)
		}
		r.mu.Unlock()
		close(held.done)
	}()
	if got := embed(ctx); len(got) > 0 {
		vec = got
	}
	return slices.Clone(vec)
}

// makeRoom drops what is too old, and the oldest while there is no room for one
// more. Called with mu held.
func (r *recall) makeRoom(now time.Time) {
	for key, held := range r.kept {
		if now.Sub(held.at) >= recallFor {
			delete(r.kept, key)
		}
	}
	for len(r.kept) >= recallMost {
		var oldest recallKey
		var at time.Time
		for key, held := range r.kept {
			if at.IsZero() || held.at.Before(at) {
				oldest, at = key, held.at
			}
		}
		delete(r.kept, oldest)
	}
}

func (r *recall) clock() time.Time {
	if r.now != nil {
		return r.now()
	}
	return time.Now()
}
