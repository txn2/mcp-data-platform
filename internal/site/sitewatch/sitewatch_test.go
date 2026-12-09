package sitewatch

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/site/sitecache"
)

type fakeConn struct {
	notify    chan *pq.Notification
	listenErr error
	ping      func() error
	closed    chan struct{}
}

func (f *fakeConn) Listen(string) error                          { return f.listenErr }
func (f *fakeConn) Ping() error                                  { return f.ping() }
func (f *fakeConn) Close() error                                 { close(f.closed); return errors.New("closed badly") }
func (f *fakeConn) NotificationChannel() <-chan *pq.Notification { return f.notify }

func watcher(f *fakeConn) *Watcher {
	f.notify, f.closed = make(chan *pq.Notification), make(chan struct{})
	w := New("unused", &sitecache.Changes{}, &sitecache.Changes{})
	w.open, w.every = func() connection { return f }, time.Millisecond
	return w
}

// confirmed reports whether c has been told it saw everything.
func confirmed(c *sitecache.Changes) bool {
	state, _ := c.StateOf(c.Generation(), time.Time{}, time.Now(), 0)
	return state == sitecache.Current
}

func TestRun_ConfirmsAndHearsChanges(t *testing.T) {
	f := &fakeConn{ping: func() error { return nil }}
	w := watcher(f)
	var told atomic.Int64
	w.OnChange = func() { told.Add(1) }
	stop, done := make(chan struct{}), make(chan struct{})
	go func() { defer close(done); w.Run(context.Background(), stop) }()
	require.Eventually(t, func() bool { return confirmed(w.routes) && confirmed(w.media) }, 5*time.Second, time.Millisecond)

	routes, media, before := w.routes.Generation(), w.media.Generation(), told.Load()
	f.notify <- &pq.Notification{Extra: PayloadMedia}
	f.notify <- &pq.Notification{Extra: "routes"}
	f.notify <- nil
	require.Eventually(t, func() bool { return w.media.Generation() == media+3 && w.routes.Generation() == routes+2 }, 5*time.Second, time.Millisecond)
	assert.Equal(t, before+3, told.Load())
	close(stop)
	<-done
	<-f.closed
}

func TestCheck_AConnectionThatDoesNotAnswerConfirmsNothing(t *testing.T) {
	for name, ping := range map[string]func() error{
		"an error": func() error { return errors.New("gone") },
		"a panic":  func() error { panic("unexpected") },
	} {
		t.Run(name, func(t *testing.T) {
			w := watcher(&fakeConn{ping: ping})
			w.conn, w.ready, w.pings = w.open(), true, make(chan error, 1)
			require.Error(t, w.check(context.Background()))
			assert.False(t, confirmed(w.routes))
		})
	}
	t.Run("silence", func(t *testing.T) {
		answer := make(chan struct{})
		w := watcher(&fakeConn{ping: func() error { <-answer; return nil }})
		w.conn, w.ready, w.pings = w.open(), true, make(chan error, 1)
		require.ErrorContains(t, w.check(context.Background()), "did not answer")
		close(answer)
		require.NoError(t, w.check(context.Background()), "the ping under way is waited for, not sent again")
	})
	t.Run("not listening yet, then refused", func(t *testing.T) {
		w := watcher(&fakeConn{})
		w.conn, w.listening = w.open(), make(chan error, 1)
		require.ErrorIs(t, w.check(context.Background()), bgloop.ErrSkipped)
		w.listening <- errors.New("refused")
		require.ErrorContains(t, w.check(context.Background()), "listening")
	})
}

func TestNew_OpensAListener(t *testing.T) {
	c := New("postgres://nobody@127.0.0.1:1/none?sslmode=disable", &sitecache.Changes{}, &sitecache.Changes{}).open()
	assert.NoError(t, c.Close())
}
