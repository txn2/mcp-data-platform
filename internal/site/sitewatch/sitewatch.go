// Package sitewatch tells a replica's site gateway when something it holds has
// changed (#2965). Triggers notify on Channel when a site's routing, its
// mounts or a managed resource changes; a replica holds one listening
// connection and pings it. An answered ping proves the changes committed
// before it are delivered. A connection that stops answering confirms nothing,
// and the gateway reads again instead of relying on what it holds.
package sitewatch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/site/sitecache"
)

// Channel is what the triggers of migration 000295 notify on, and PayloadMedia
// the payload of a change to managed resources alone.
const (
	Channel      = "site_changed"
	PayloadMedia = "media"
)

const (
	pingEvery        = 500 * time.Millisecond
	pingTimeout      = time.Second
	firstReconnect   = 500 * time.Millisecond
	slowestReconnect = 10 * time.Second
)

// connection is the listening connection; *pq.Listener is one.
type connection interface {
	Listen(channel string) error
	Ping() error
	Close() error
	NotificationChannel() <-chan *pq.Notification
}

// Watcher keeps the two counts current.
type Watcher struct {
	routes, media *sitecache.Changes
	// OnChange, when set, is called at each change, and must not block.
	OnChange func()
	open     func() connection
	every    time.Duration

	conn      connection
	listening chan error
	ready     bool
	pings     chan error
	sent      time.Time
	pinging   bool
}

// New watches over a connection of its own to dsn. routes moves when a site's
// routing or mounts change, and media then and when a managed resource does.
func New(dsn string, routes, media *sitecache.Changes) *Watcher {
	return &Watcher{routes: routes, media: media, every: pingEvery, open: func() connection {
		return pq.NewListener(dsn, firstReconnect, slowestReconnect, nil)
	}}
}

// Run watches until ctx ends or stop is closed.
func (w *Watcher) Run(ctx context.Context, stop <-chan struct{}) {
	w.conn, w.listening, w.pings = w.open(), make(chan error, 1), make(chan error, 1)
	// Listen waits for a first connection, however long that takes.
	go func() { w.listening <- w.conn.Listen(Channel) }()
	var loops sync.WaitGroup
	loops.Go(func() {
		bgloop.Consume(ctx, bgloop.Events[*pq.Notification]{
			Name: bgloop.NameSiteChanges, C: w.conn.NotificationChannel(), Stop: stop, SpanPerUnit: true,
			Body: func(_ context.Context, n *pq.Notification) error { w.notified(n); return nil },
		})
	})
	bgloop.Run(ctx, bgloop.Loop{Name: bgloop.NameSiteWatch, Every: w.every, Stop: stop, SpanPerUnit: true, Body: w.check})
	loops.Wait()
	// A ping to a server that went away holds the connection's lock until its
	// socket fails, so closing it never holds up a shutdown.
	go func() {
		if err := w.conn.Close(); err != nil {
			slog.Debug("sites: closing the change listener", "error", logsan.SanitizeForLog(err.Error()))
		}
	}()
}

// check confirms that this replica has seen every change, once it listens.
func (w *Watcher) check(context.Context) error {
	if !w.ready {
		select {
		case err := <-w.listening:
			if err != nil {
				return fmt.Errorf("listening for site changes: %w", err)
			}
			w.ready = true
			w.notified(nil)
		default:
			return bgloop.ErrSkipped
		}
	}
	if !w.pinging {
		w.pinging, w.sent = true, time.Now()
		go func() { w.pings <- ping(w.conn) }()
	}
	timer := time.NewTimer(pingTimeout)
	defer timer.Stop()
	select {
	case err := <-w.pings:
		w.pinging = false
		if err != nil {
			return fmt.Errorf("the site change listener: %w", err)
		}
		w.routes.Confirm(w.sent)
		w.media.Confirm(w.sent)
		return nil
	case <-timer.C:
		return errors.New("the site change listener did not answer")
	}
}

// ping is the connection's, whose driver panics on an answer it does not
// expect.
func ping(c connection) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("pinging: %v", r)
		}
	}()
	return c.Ping() //nolint:wrapcheck // wrapped by the caller
}

// notified records one notification; nil is a reconnect, which may have missed
// any number of them.
func (w *Watcher) notified(n *pq.Notification) {
	if w.OnChange != nil {
		w.OnChange()
	}
	w.media.Changed()
	if n == nil || n.Extra != PayloadMedia {
		w.routes.Changed()
	}
}
