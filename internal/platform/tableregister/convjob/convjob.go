// Package convjob runs the conversions of CSV files to Parquet a table
// registration starts (#3147) apart from the requests that start them: a
// request answers at once, and the conversion goes on after it has ended.
//
// A replica runs at most a few at a time, each within a time bound, and each
// reports how far it has read every few seconds while it runs or waits its
// turn. The report is what lets a record tell a running conversion from one a
// stopped replica was running, and what stops a conversion that a later one
// replaced.
package convjob

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
)

// Defaults a Runner is built with when New is given none.
const (
	DefaultLimit   = 2
	DefaultTimeout = 6 * time.Hour
	DefaultEvery   = 5 * time.Second
)

// Runner runs conversions apart from the requests that start them.
type Runner struct {
	slots   chan struct{}
	timeout time.Duration
	every   time.Duration
	wg      sync.WaitGroup
}

// New makes a Runner that runs at most limit conversions at once, stops each
// after timeout, and has each report every interval. A value at or below zero
// takes its default.
func New(limit int, timeout, every time.Duration) *Runner {
	if limit <= 0 {
		limit = DefaultLimit
	}
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	if every <= 0 {
		every = DefaultEvery
	}
	return &Runner{slots: make(chan struct{}, limit), timeout: timeout, every: every}
}

// Progress is how far a conversion has read of its total. The conversion sets
// it as it reads; the report reads it.
type Progress struct {
	read, total atomic.Int64
}

// Set records read of total bytes.
func (p *Progress) Set(read, total int64) {
	p.read.Store(read)
	p.total.Store(total)
}

// Get is read of total bytes.
func (p *Progress) Get() (read, total int64) {
	return p.read.Load(), p.total.Load()
}

// Report records a conversion's progress, and is false when the conversion is
// no longer wanted: it is then stopped.
type Report func(ctx context.Context, read, total int64) bool

// Go runs work apart from ctx's cancellation, which belongs to the request
// that started it, within the Runner's time bound, once a slot is free. While
// work runs or waits, report is called every interval with its progress; a
// false report cancels the context work is given. Work that waited past the
// bound is given a context already done, so it can record why.
func (r *Runner) Go(ctx context.Context, report Report, work func(ctx context.Context, p *Progress)) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.timeout)
	r.wg.Go(func() {
		defer cancel()
		p := &Progress{}
		stop := r.beat(ctx, cancel, report, p)
		defer stop()
		select {
		case r.slots <- struct{}{}:
			defer func() { <-r.slots }()
		case <-ctx.Done():
		}
		work(ctx, p)
	})
}

// beat calls report every interval until the returned stop is called or the
// context ends, and cancels it on a false report.
func (r *Runner) beat(ctx context.Context, cancel context.CancelFunc, report Report, p *Progress) func() {
	done, finished := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(finished)
		bgloop.Run(ctx, bgloop.Loop{
			Name: bgloop.NameTableConversions, Every: r.every, Stop: done, Child: true,
			Body: func(ctx context.Context) error {
				if read, total := p.Get(); !report(ctx, read, total) {
					cancel()
					return bgloop.ErrStop
				}
				return nil
			},
		})
	}()
	return func() {
		close(done)
		<-finished
	}
}

// Wait returns once every conversion started has finished.
func (r *Runner) Wait() {
	r.wg.Wait()
}
