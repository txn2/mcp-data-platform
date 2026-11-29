package knowledge

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// allowanceAfter reports zero on its first read and grown on every read after.
func allowanceAfter(grown time.Duration) (func(context.Context) time.Duration, *atomic.Int32) {
	var reads atomic.Int32
	return func(context.Context) time.Duration {
		if reads.Add(1) == 1 {
			return 0
		}
		return grown
	}, &reads
}

// TestWaitForEmbed_ABackgroundInputThatArrivedLateExtendsTheBound: background
// work reaching the server after the search began is read when the bound runs
// out, and the search keeps waiting for it (#2857).
func TestWaitForEmbed_ABackgroundInputThatArrivedLateExtendsTheBound(t *testing.T) {
	allowance, reads := allowanceAfter(200 * time.Millisecond)
	ctx, cancel := waitForEmbed(context.Background(), 50*time.Millisecond, allowance)
	defer cancel()
	select {
	case <-ctx.Done():
		t.Fatalf("the bound ran out at the base with the allowance grown since: %v", context.Cause(ctx))
	case <-time.After(150 * time.Millisecond):
	}
	select {
	case <-ctx.Done():
		if !errors.Is(context.Cause(ctx), context.DeadlineExceeded) {
			t.Fatalf("cause = %v, want DeadlineExceeded", context.Cause(ctx))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the extended bound never ran out")
	}
	if n := reads.Load(); n != 3 {
		t.Errorf("the allowance was read %d times; want at the start, at the base and at the extension", n)
	}
}

// TestWaitForEmbed_NoBackgroundWorkEndsAtTheBase: with no allowance at either
// read, the bound is the base alone.
func TestWaitForEmbed_NoBackgroundWorkEndsAtTheBase(t *testing.T) {
	ctx, cancel := waitForEmbed(context.Background(), 30*time.Millisecond, func(context.Context) time.Duration { return 0 })
	defer cancel()
	select {
	case <-ctx.Done():
		if !errors.Is(context.Cause(ctx), context.DeadlineExceeded) {
			t.Fatalf("cause = %v", context.Cause(ctx))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the bound never ran out")
	}
}

// TestWaitForEmbed_ExtendsOnce: an allowance that keeps growing extends the
// bound once, so the wait is bounded.
func TestWaitForEmbed_ExtendsOnce(t *testing.T) {
	var n atomic.Int64
	grow := func(context.Context) time.Duration { return time.Duration(n.Add(1)) * 40 * time.Millisecond }
	start := time.Now()
	ctx, cancel := waitForEmbed(context.Background(), 20*time.Millisecond, grow)
	defer cancel()
	<-ctx.Done()
	if took := time.Since(start); took > time.Second {
		t.Errorf("the wait took %s; a growing allowance must extend it once", took)
	}
}

// TestWaitForEmbed_CancelStopsTheWait: the caller's cancel ends it at once.
func TestWaitForEmbed_CancelStopsTheWait(t *testing.T) {
	ctx, cancel := waitForEmbed(context.Background(), time.Hour, func(context.Context) time.Duration { return 0 })
	cancel()
	if !errors.Is(context.Cause(ctx), context.Canceled) {
		t.Errorf("cause = %v, want Canceled", context.Cause(ctx))
	}
}
