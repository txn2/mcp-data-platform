package convjob

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGo_OutlivesTheRequest: the work runs after the context that started it
// is canceled, and reports its progress while it runs.
func TestGo_OutlivesTheRequest(t *testing.T) {
	r := New(1, time.Minute, time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	var reported atomic.Int64
	release := make(chan struct{})
	var ran atomic.Bool
	r.Go(ctx, func(_ context.Context, read, total int64) bool {
		if total == 10 {
			reported.Store(read)
		}
		return true
	}, func(ctx context.Context, p *Progress) {
		p.Set(4, 10)
		<-release
		ran.Store(ctx.Err() == nil)
	})
	cancel()
	require.Eventually(t, func() bool { return reported.Load() == 4 }, 5*time.Second, time.Millisecond)
	close(release)
	r.Wait()
	assert.True(t, ran.Load(), "the request's end does not end the work")
}

// TestGo_AFalseReportStopsTheWork: a conversion a later one replaced is
// stopped at its next report.
func TestGo_AFalseReportStopsTheWork(t *testing.T) {
	r := New(1, time.Minute, time.Millisecond)
	var stopped atomic.Bool
	r.Go(context.Background(), func(context.Context, int64, int64) bool { return false },
		func(ctx context.Context, _ *Progress) {
			<-ctx.Done()
			stopped.Store(true)
		})
	r.Wait()
	assert.True(t, stopped.Load())
}

// TestGo_OneSlotAtATime: with one slot the second waits for the first, and
// work that waited past the bound is given a context already done.
func TestGo_OneSlotAtATime(t *testing.T) {
	r := New(1, time.Minute, time.Hour)
	release := make(chan struct{})
	var running, most atomic.Int32
	work := func(context.Context, *Progress) {
		n := running.Add(1)
		if n > most.Load() {
			most.Store(n)
		}
		<-release
		running.Add(-1)
	}
	ok := func(context.Context, int64, int64) bool { return true }
	r.Go(context.Background(), ok, work)
	r.Go(context.Background(), ok, work)
	require.Eventually(t, func() bool { return running.Load() == 1 }, 5*time.Second, time.Millisecond)
	close(release)
	r.Wait()
	assert.EqualValues(t, 1, most.Load())

	bounded := New(1, 10*time.Millisecond, time.Hour)
	block := make(chan struct{})
	var holding atomic.Bool
	bounded.Go(context.Background(), ok, func(context.Context, *Progress) { holding.Store(true); <-block })
	// The second job is started only once the first holds the one slot, so
	// it is the one left waiting past the bound.
	require.Eventually(t, func() bool { return holding.Load() && len(bounded.slots) == 1 }, 5*time.Second, time.Millisecond)
	var late atomic.Bool
	bounded.Go(context.Background(), ok, func(ctx context.Context, _ *Progress) { late.Store(ctx.Err() != nil) })
	require.Eventually(t, late.Load, 5*time.Second, time.Millisecond)
	close(block)
	bounded.Wait()
}

func TestNew_Defaults(t *testing.T) {
	r := New(0, 0, 0)
	assert.Equal(t, DefaultLimit, cap(r.slots))
	assert.Equal(t, DefaultTimeout, r.timeout)
	assert.Equal(t, DefaultEvery, r.every)
}
