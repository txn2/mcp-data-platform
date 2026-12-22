// Package capturegate is how often one person may have a page drawn for
// them, and the one-at-a-time turn every drawing on a replica waits for, so
// a capture never takes the renderer from the tiles (#2949, #2980). A site
// page and a portal asset are captured through the same gate. The limit is
// ten a minute unless the deployment sets sites.captures_per_minute.
package capturegate

import (
	"context"
	"fmt"
	"sync"
	"time"
)

const (
	// PerMinute is how many captures one person makes in a minute, on each
	// replica, unless the deployment sets sites.captures_per_minute.
	PerMinute = 10
	// waitForTurn bounds the wait for the captures ahead of this one.
	waitForTurn = 30 * time.Second
)

// RefusalError is a capture refused for being one too many or waiting too long;
// its text is the caller's to read.
type RefusalError struct{ Msg string }

func (r *RefusalError) Error() string { return r.Msg }

// Gate counts each person's captures and hands out the turn.
type Gate struct {
	// Now is the clock; time.Now when nil.
	Now  func() time.Time
	turn chan struct{}

	mu    sync.Mutex
	taken map[string][]time.Time
	// perMinute is the limit, PerMinute when zero.
	perMinute int
}

// SetPerMinute sets how many captures one person makes in a minute; zero or
// less is PerMinute.
func (g *Gate) SetPerMinute(n int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.perMinute = max(n, 0)
}

// limit is the captures one person makes in a minute. The caller holds mu.
func (g *Gate) limit() int {
	if g.perMinute > 0 {
		return g.perMinute
	}
	return PerMinute
}

// New returns a gate of its own.
func New() *Gate {
	return &Gate{turn: make(chan struct{}, 1), taken: map[string][]time.Time{}}
}

var shared = New()

// Shared is the replica's gate, which every capture surface waits on.
func Shared() *Gate { return shared }

func (g *Gate) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

// Allow counts one capture against who's minute, refusing the one past the
// limit.
func (g *Gate) Allow(who string) error {
	return g.AllowN(who, 1)
}

// AllowN counts n pages against who's minute at once (#3245), refusing the
// call that would take who past the limit and counting none of its pages.
func (g *Gate) AllowN(who string, n int) error {
	now := g.now()
	g.mu.Lock()
	defer g.mu.Unlock()
	// Everyone's, so the map holds only people of the last minute.
	for k, times := range g.taken {
		for len(times) > 0 && now.Sub(times[0]) >= time.Minute {
			times = times[1:]
		}
		if g.taken[k] = times; len(times) == 0 {
			delete(g.taken, k)
		}
	}
	mine := g.taken[who]
	limit := g.limit()
	if len(mine)+n > limit {
		return refusal(now, mine, limit, n)
	}
	for range n {
		mine = append(mine, now)
	}
	g.taken[who] = mine
	return nil
}

// refusal is the answer to a call of n pages that the limit has no room for:
// when it can go, or, for one larger than the limit, that it never can.
func refusal(now time.Time, mine []time.Time, limit, n int) *RefusalError {
	if n > limit {
		return &RefusalError{Msg: fmt.Sprintf("This call draws %d pages, and you can capture at most %d in a minute. Ask for fewer pages.", n, limit)}
	}
	// The pages the call needs free up as the oldest ones leave the minute.
	oldest := mine[len(mine)+n-limit-1]
	wait := int((time.Minute - now.Sub(oldest) + time.Second - 1) / time.Second)
	if n == 1 {
		return &RefusalError{Msg: fmt.Sprintf("You have captured %d pages in the last minute. Try again in %d seconds.", limit, wait)}
	}
	return &RefusalError{Msg: fmt.Sprintf("This call draws %d pages, and you have captured %d of your %d in the last minute. Try again in %d seconds, or ask for fewer pages.", n, len(mine), limit, wait)}
}

// Held is how many people the gate counts captures for now.
func (g *Gate) Held() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.taken)
}

// Take waits for the replica's other captures and returns the release.
func (g *Gate) Take(ctx context.Context) (func(), error) {
	t := time.NewTimer(waitForTurn)
	defer t.Stop()
	select {
	case g.turn <- struct{}{}:
		return func() { <-g.turn }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("waiting to capture: %w", ctx.Err())
	case <-t.C:
		return nil, &RefusalError{Msg: "Other pages are being captured. Try again in a minute."}
	}
}
