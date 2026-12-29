package embedding

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

// unansweredSignal is a shared signal whose database does not answer: every
// exchange lasts until its own time limit.
type unansweredSignal struct{}

func (unansweredSignal) Mark(ctx context.Context) error  { return unanswered(ctx) }
func (unansweredSignal) Clear(ctx context.Context) error { return unanswered(ctx) }
func (unansweredSignal) Busy(context.Context) (bool, error) {
	return false, errors.New("no answer")
}

// silentProvider never answers: it ends with its context.
type silentProvider struct{ Provider }

func (silentProvider) Embed(ctx context.Context, _ string) ([]float32, error) {
	return nil, unanswered(ctx)
}

func unanswered(ctx context.Context) error {
	<-ctx.Done()
	return fmt.Errorf("no answer: %w", ctx.Err())
}

// Searches that begin while the database is slow each wrote the shared mark
// again, one after another and past their own time limit, so the last of ten
// waited ten seconds more than it may (#3698). None waits for another's now.
func TestGate_SearchesDoNotQueueBehindASlowSharedSignal(t *testing.T) {
	const searches = 10
	g := NewGate(0)
	g.Share(unansweredSignal{}, 0)
	p := g.Interactive(silentProvider{NewNoopProvider(4)})

	var wg sync.WaitGroup
	took := make([]time.Duration, searches)
	for i := range searches {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			began := time.Now()
			_, _ = p.Embed(ctx, "harbor")
			took[i] = time.Since(began)
		})
	}
	wg.Wait()
	for i, d := range took {
		// One exchange with the signal is a second at most; ten in a row are ten.
		if d > signalTimeout+2*time.Second {
			t.Errorf("search %d took %s with a time limit of 200ms", i, d.Round(time.Millisecond))
		}
	}
}
