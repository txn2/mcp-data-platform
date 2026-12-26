package apiknowledge

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/advisorylock"
	"github.com/txn2/mcp-data-platform/internal/bgloop"
)

// LockKey is the advisory lock a pass holds, so one replica checks at a time.
const LockKey int64 = 4713210406

// pollInterval is how often the loop asks which catalogs are due; the
// interval a catalog is checked at is its own.
const pollInterval = time.Minute

// Loop checks every catalog whose scheduled knowledge check has come.
type Loop struct {
	Service *Service
	DB      *sql.DB
	poll    time.Duration

	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

// Start begins the loop; it checks at once.
func (l *Loop) Start(ctx context.Context) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cancel != nil {
		return
	}
	ctx, l.cancel = context.WithCancel(ctx)
	l.done = make(chan struct{})
	go func(done chan struct{}) {
		defer close(done)
		every := l.poll
		if every <= 0 {
			every = pollInterval
		}
		bgloop.Run(ctx, bgloop.Loop{Name: bgloop.NameAPIKnowledgeRefresh, Every: every, Immediate: true, Body: l.RunOnce})
	}(l.done)
}

// Stop ends the loop and waits for a pass in progress.
func (l *Loop) Stop() {
	if l == nil {
		return
	}
	l.mu.Lock()
	cancel, done := l.cancel, l.done
	l.cancel = nil
	l.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	<-done
}

// RunOnce checks the due catalogs under the advisory lock, returning
// bgloop.ErrSkipped when another replica holds it. A catalog whose check
// fails is stamped with the failure and checked again an interval on.
func (l *Loop) RunOnce(ctx context.Context) error {
	release, ok, err := advisorylock.Try(ctx, l.DB, advisorylock.ID(LockKey))
	if err != nil {
		return err
	}
	if !ok {
		return bgloop.ErrSkipped
	}
	defer release()
	if err := l.Service.Revoked(ctx); err != nil {
		logWarn(ctx, "api knowledge: the trust sweep failed", "", err)
	}
	due, err := l.Service.Store.Due(ctx, time.Now())
	if err != nil {
		return err
	}
	again, err := l.Service.TrustedAgain(ctx)
	if err != nil {
		logWarn(ctx, "api knowledge: finding the catalogs that are trusted again failed", "", err)
	}
	due = append(due, again...)
	slices.Sort(due)
	for _, catalog := range slices.Compact(due) {
		if _, err := l.Service.Check(ctx, catalog, TriggerSchedule, ""); err != nil && !errors.Is(err, context.Canceled) {
			logWarn(ctx, "api knowledge: a scheduled check failed", catalog, err)
		}
	}
	return nil
}
