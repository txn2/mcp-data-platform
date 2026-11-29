package knowledge

import (
	"context"
	"sync"
	"time"
)

// waitForEmbed bounds a search's intent embed: base plus the allowance for
// the background input at the embedding server, read when the embed starts
// and read again when that bound runs out (#2857). A background request can
// reach the server a moment after the search began, and a CPU server finishes
// the input it has begun before the search's: read only at the start, the
// allowance was zero for that search, which gave up at base and was ranked by
// words alone while the embedder was about to answer it (the nightly's search
// took exactly 5.0 seconds and fell back to lexical). The second read extends
// the bound by however much the allowance grew, once, so the total never
// passes base plus the largest allowance either read reported.
//
// The returned context's error is context.Canceled when the bound ran out
// (its cause is context.DeadlineExceeded), and the cancel function must be
// called.
func waitForEmbed(ctx context.Context, base time.Duration, allowance func(context.Context) time.Duration) (context.Context, context.CancelFunc) {
	granted := allowance(ctx)
	ectx, cancel := context.WithCancelCause(ctx)
	var mu sync.Mutex
	var timer *time.Timer
	extended := false
	var expire func()
	expire = func() {
		now := allowance(ctx)
		mu.Lock()
		defer mu.Unlock()
		if !extended && now > granted {
			extended = true
			extra := now - granted
			granted = now
			timer = time.AfterFunc(extra, expire)
			return
		}
		cancel(context.DeadlineExceeded)
	}
	mu.Lock()
	timer = time.AfterFunc(base+granted, expire)
	mu.Unlock()
	return ectx, func() {
		mu.Lock()
		timer.Stop()
		mu.Unlock()
		cancel(context.Canceled)
	}
}
