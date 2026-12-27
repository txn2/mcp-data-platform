// Package readahead reads the automations' sources once after a start, before a
// page asks what they use (#3633). What is read of a source is kept in memory
// by each replica, so without this the first request to each one waits for
// every source.
package readahead

import (
	"context"
	"log/slog"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpserver/applicationwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/projectwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/secretwire"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// Start reads beside the requests, one source at a time, and returns what
// stops it. It does not hold up the start. It runs once and is no loop of
// internal/bgloop: a loop that has not succeeded for a day raises an alert.
func Start(ctx context.Context, p *platform.Platform) (stop func()) {
	if p == nil || p.DB() == nil {
		return func() {}
	}
	return inOrder(ctx, []func(context.Context) error{
		func(ctx context.Context) error { return secretwire.ReadAhead(ctx, p) },
		func(ctx context.Context) error { return projectwire.ReadAhead(ctx, p) },
		func(ctx context.Context) error { return applicationwire.ReadAhead(ctx, p) },
	})
}

// inOrder does the reads one after the other beside its caller.
func inOrder(ctx context.Context, reads []func(context.Context) error) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		began := time.Now()
		for _, read := range reads {
			err := read(ctx)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				// The page reads the sources itself, as it did before.
				slog.WarnContext(ctx, "automations: reading their sources ahead failed", "error", logsan.SanitizeForLog(err.Error()))
			}
		}
		slog.InfoContext(ctx, "automations: sources read ahead", "duration_ms", time.Since(began).Milliseconds())
	}()
	return func() { cancel(); <-done }
}
