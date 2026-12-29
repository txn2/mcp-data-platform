package knowledge

import (
	"context"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/embedding"
)

// wordsProviderTimeout is how long a source may take in a search by words
// (Query.ByWords), which answers what somebody is typing: one that needs longer
// is named in Result.Failed, and the full search that follows has its results.
const wordsProviderTimeout = 800 * time.Millisecond

// timeLimit is the longest q may take in all, whatever a source does, or zero
// when an operator removed one of the limits it is made of: reading an attribute
// filter or a lineage, the embed with its largest allowance, and the sources.
func (r *Router) timeLimit(q Query) time.Duration {
	source := r.sourceTimeout(q)
	switch {
	case source <= 0, !q.ByWords && r.embedTimeout <= 0:
		return 0
	case q.ByWords:
		return 2 * source
	}
	return r.embedTimeout + embedding.MaxSearchAllowance + 2*source
}

// sourceTimeout is how long one source may take to answer q, zero or less for
// no limit.
func (r *Router) sourceTimeout(q Query) time.Duration {
	if q.ByWords && (r.providerTimeout <= 0 || r.providerTimeout > wordsProviderTimeout) {
		return wordsProviderTimeout
	}
	return r.providerTimeout
}

// limited is ctx with a deadline d from now, or ctx itself when d is no limit.
func limited(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, d)
}

// within is what fn answers, or ctx's error as soon as ctx ends, whether or not
// fn has: a store that takes long to notice that its context ended does not hold
// up the search (#3698). What fn answers after that is dropped, so fn writes to
// nothing its caller reads. A panic in fn is its error, since nothing above
// another goroutine can recover it.
func within[T any](ctx context.Context, what string, fn func(context.Context) (T, error)) (T, error) {
	type answer struct {
		value T
		err   error
	}
	done := make(chan answer, 1)
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				done <- answer{err: fmt.Errorf("panic in %s: %v", what, rec)}
			}
		}()
		value, err := fn(ctx)
		done <- answer{value, err}
	}()
	select {
	case a := <-done:
		return a.value, a.err
	case <-ctx.Done():
		var none T
		return none, fmt.Errorf("no answer in time from %s: %w", what, ctx.Err())
	}
}
