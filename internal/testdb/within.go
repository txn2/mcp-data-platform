//go:build integration

package testdb

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	// tries is how often a read that took too long is run again: the first one
	// fills the database's memory, and other packages' tests run beside it.
	tries = 4
	// spins is a fixed piece of work, and spinTime what it takes on the machine
	// the limits were set on while nothing else runs there.
	spins    = 20_000_000
	spinTime = 28 * time.Millisecond
	// spinners is how many cores do that work at once: a long list is read by as
	// many, the statements of a page and the workers of each. One core alone says
	// nothing of a machine that has few, or whose others are taken.
	spinners = 4
	// mostSlowness is the most a limit is stretched. The lists these limits hold
	// were ten times slower than theirs and more.
	mostSlowness = 5
)

// Within holds a read to a time, for a list with as many rows as a large
// installation has. The limit is for a machine with nothing else to do: it is
// stretched by how much slower than that this one is at the time of the read.
// It fails when none of a few runs is as fast.
func Within(t *testing.T, limit time.Duration, name string, read func() error) {
	t.Helper()
	best, slow := time.Duration(0), 0.0
	for i := range tries {
		before := slowness()
		began := time.Now()
		if err := read(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		took, now := time.Since(began), max(before, slowness())
		if i == 0 || float64(took)/now < float64(best)/slow {
			best, slow = took, now
		}
		if float64(best) < float64(limit)*slow {
			t.Logf("%s: %s, on a machine %.1f times slower", name, best.Round(time.Millisecond), slow)
			return
		}
	}
	t.Errorf("%s took %s on a machine %.1f times slower, and is to take less than %s on one that is not", name, best.Round(time.Millisecond), slow, limit)
}

// slowness is how many times slower than the machine the limits were set on
// this one is now, at least 1.
func slowness() float64 {
	var g sync.WaitGroup
	var sum atomic.Uint64 // the work has to be done to know it
	began := time.Now()
	for n := range uint64(spinners) {
		g.Go(func() { sum.Add(spin(n + 1)) })
	}
	g.Wait()
	took := time.Since(began)
	if sum.Load() == 0 {
		return 1
	}
	return min(max(float64(took)/float64(spinTime), 1), mostSlowness)
}

func spin(x uint64) uint64 {
	for range spins {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
	}
	return x
}
