package people

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/pglisten"
)

// Channel is what the people tables' triggers notify on a change.
const Channel = "people_changed"

// pollEvery reloads when no notification arrives: a notification sent while
// the LISTEN connection was down is lost.
const pollEvery = time.Minute

// Reloader keeps a resolver current on one replica.
type Reloader struct {
	resolver *Resolver
	dsn      string

	wake     chan struct{}
	stop     chan struct{}
	done     chan struct{}
	listener *pglisten.Listener
	started  atomic.Bool
	once     sync.Once
}

// NewReloader returns a reloader for resolver; dsn opens the LISTEN
// connection, and an empty dsn polls only.
func NewReloader(resolver *Resolver, dsn string) *Reloader {
	return &Reloader{
		resolver: resolver, dsn: dsn, wake: make(chan struct{}, 1),
		stop: make(chan struct{}), done: make(chan struct{}),
	}
}

// Notify wakes the loop; the listener calls it on every notification.
func (r *Reloader) Notify() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// Start loads once and starts the loop. A failed first load is logged and
// retried by the loop: until one succeeds every person presents no roles; a
// key bound to nobody keeps its own.
func (r *Reloader) Start(ctx context.Context) error {
	if r == nil {
		return nil
	}
	if err := r.resolver.Reload(ctx); err != nil {
		slog.WarnContext(ctx, "people: first load failed; every person is refused until it succeeds",
			"error", logsan.SanitizeForLog(err.Error()))
	}
	if r.dsn != "" {
		r.listener = pglisten.New(r.dsn, Channel, r)
		go func() {
			if err := r.listener.Start(context.WithoutCancel(ctx)); err != nil && !errors.Is(err, net.ErrClosed) {
				slog.WarnContext(ctx, "people: not woken by changes; polling only", "error", logsan.SanitizeForLog(err.Error()))
			}
		}()
	}
	r.started.Store(true)
	go func() {
		defer close(r.done)
		bgloop.Run(context.WithoutCancel(ctx), bgloop.Loop{
			Name: bgloop.NamePeopleReload, Every: pollEvery, Wake: r.wake, Stop: r.stop,
			Body: r.resolver.Reload,
		})
	}()
	return nil
}

// Stop ends the loop and the LISTEN connection.
func (r *Reloader) Stop(context.Context) error {
	if r == nil {
		return nil
	}
	r.once.Do(func() {
		if r.listener != nil {
			r.listener.Stop()
		}
		close(r.stop)
		if r.started.Load() {
			<-r.done
		}
	})
	return nil
}
