package live

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/pglisten"
)

// Judge decides whether a person may know of a change. Each question is asked with
// the context of the stream's own request, authenticated moments ago.
type Judge struct {
	// Discussion reports whether the caller reads at least one of the threads
	// about item.
	Discussion func(ctx context.Context, item string, threads []string) (bool, error)
	// Chat reports whether the caller opens the chat.
	Chat func(ctx context.Context, chat string) (bool, error)
	// Note reports whether the caller's Inbox shows them the notification, unread,
	// and whether the desktop app alerts them to it now. alert is false when the
	// question is not about an alert.
	Note func(ctx context.Context, person string, id int64, alert bool) (inbox, alerts bool, err error)
	// Since lists the notifications that person's Inbox began to show in the last
	// away, unread, the newest at most as many as a stream holds.
	Since func(ctx context.Context, person string, away time.Duration, most int) ([]int64, error)
}

const (
	// maxOpen is how many streams one person holds on one replica. A browser
	// opens one for all of its tabs.
	maxOpen = 12
	// atOnce is how many streams of one replica ask the database at one time.
	atOnce = 8
	// shownAfter is added to the wait for a notification, so that it is there
	// when it is asked for.
	shownAfter = 50 * time.Millisecond
	// maxDue is how many notifications a replica waits to tell of. One past that
	// is in the Inbox, which its reader's page reads at its interval.
	maxDue = 10_000
)

// ErrTooMany refuses a stream to a person who holds as many as they may, and
// ErrStopping one on a replica that is about to stop.
var (
	ErrTooMany  = errors.New("too many live connections are open")
	ErrStopping = errors.New("this replica is stopping")
)

// Hub holds the open streams of one replica.
type Hub struct {
	db    *sql.DB
	dsn   string
	judge Judge
	slots chan struct{}

	mu       sync.Mutex
	stopping bool
	streams  map[string]map[*stream]struct{} // by person
	watchers map[string]map[*stream]struct{} // by what they watch
	due      map[int64]*time.Timer
	tests    map[string]*test
	writing  map[string]map[string]time.Time // by chat and person, until when
}

// New returns a hub over db. dsn opens its own connection for LISTEN.
func New(db *sql.DB, dsn string) *Hub {
	return &Hub{
		db: db, dsn: dsn, slots: make(chan struct{}, atOnce),
		streams: map[string]map[*stream]struct{}{}, watchers: map[string]map[*stream]struct{}{},
		due: map[int64]*time.Timer{}, tests: map[string]*test{}, writing: map[string]map[string]time.Time{},
	}
}

// Judged gives the hub its judge. It is called once, before a stream is opened.
func (h *Hub) Judged(j Judge) { h.judge = j }

// Start receives what changes until stop is called. Until the connection is there,
// and while it is away, pages read at their interval.
// Without a judge, where the portal is off, there is nobody to tell. Nil-safe, as
// Close is.
func (h *Hub) Start(ctx context.Context) (stop func()) {
	if h == nil || h.judge.Note == nil {
		return func() {}
	}
	l := pglisten.NewReceiver(h.dsn, Channel, h)
	var starting sync.WaitGroup
	starting.Go(func() {
		if err := l.Start(ctx); err != nil {
			slog.Warn("live updates: listening failed; open pages read at an interval", "error", logsan.SanitizeForLog(err.Error()))
			return
		}
		// What changed before that was not heard.
		h.Missed()
	})
	stopHere := make(chan struct{})
	var here sync.WaitGroup
	here.Go(func() {
		bgloop.Run(ctx, bgloop.Loop{Name: bgloop.NamePortalHere, Every: hereEvery, Stop: stopHere, Body: h.sayAllHere})
	})
	return func() {
		close(stopHere)
		here.Wait()
		l.Stop()
		starting.Wait()
		h.Close()
	}
}

// Close ends every stream and opens no more: an HTTP server that waits for its
// requests to end would wait for them until its last second.
func (h *Hub) Close() {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.stopping = true
	for id, t := range h.due {
		t.Stop()
		delete(h.due, id)
	}
	for s := range h.all() {
		s.finish()
	}
}

// all is every open stream. The caller holds mu.
func (h *Hub) all() func(func(*stream) bool) {
	return func(yield func(*stream) bool) {
		for _, held := range h.streams {
			for s := range held {
				if !yield(s) {
					return
				}
			}
		}
	}
}

// add opens a stream.
func (h *Hub) add(s *stream) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case h.stopping:
		return ErrStopping
	case len(h.streams[s.person]) >= maxOpen:
		return ErrTooMany
	}
	put(h.streams, s.person, s)
	for _, item := range s.watch {
		put(h.watchers, item, s)
	}
	return nil
}

func (h *Hub) remove(s *stream) {
	h.mu.Lock()
	defer h.mu.Unlock()
	take(h.streams, s.person, s)
	for _, item := range s.watch {
		take(h.watchers, item, s)
	}
}

func put(in map[string]map[*stream]struct{}, key string, s *stream) {
	if in[key] == nil {
		in[key] = map[*stream]struct{}{}
	}
	in[key][s] = struct{}{}
}

func take(from map[string]map[*stream]struct{}, key string, s *stream) {
	delete(from[key], s)
	if len(from[key]) == 0 {
		delete(from, key)
	}
}

// of is the streams under key. The caller holds mu.
func of(in map[string]map[*stream]struct{}, key string) []*stream {
	return slices.Collect(maps.Keys(in[key]))
}

// Missed implements pglisten.Receiver: whatever changed while the connection was
// away was told to nobody here.
func (h *Hub) Missed() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.all() {
		s.missed()
	}
}

// Receive implements pglisten.Receiver. It asks the database nothing: what may
// concern a stream is noted there, and the stream judges it.
func (h *Hub) Receive(payload string) {
	var c change
	if err := json.Unmarshal([]byte(payload), &c); err != nil {
		return // not one of ours, or of a later release
	}
	if c.Ended != "" {
		h.end(c.Ended)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case c.Test != "":
		h.askTest(c)
	case c.Heard != "":
		h.heard(c)
	case c.Chat != "":
		h.chatted(c)
	case c.On != "":
		for _, s := range of(h.watchers, c.On) {
			s.said(c.On, c.Thread)
		}
	case c.Note != 0:
		h.noted(c)
	case c.To != "":
		for _, s := range of(h.streams, c.To) {
			s.inboxChanged()
		}
	}
}

// end ends the streams of a session here.
func (h *Hub) end(session string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.all() {
		if s.session == session {
			s.finish()
		}
	}
}

// noted hands a new notification to its reader's streams once the Inbox shows it.
// One whose time is put off waits anew. The caller holds mu.
func (h *Hub) noted(c change) {
	if t := h.due[c.Note]; t != nil {
		t.Stop()
		delete(h.due, c.Note)
	}
	if c.WaitMS <= 0 {
		h.show(c)
		return
	}
	// Whose page is not open now may have it open when the wait is over.
	if h.stopping || len(h.due) >= maxDue {
		return
	}
	h.due[c.Note] = time.AfterFunc(time.Duration(c.WaitMS)*time.Millisecond+shownAfter, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.due, c.Note)
		h.show(c)
	})
}

func (h *Hub) show(c change) {
	for _, s := range of(h.streams, c.To) {
		s.noted(c.Note)
	}
}

// missedBy notes what a page of the desktop app was not told while it had no
// stream, so that a connection that broke loses no alert. It is asked after the
// stream is among the open ones: what is both found and told is noted once.
func (h *Hub) missedBy(ctx context.Context, s *stream, away time.Duration) error {
	if !s.app || away <= 0 {
		return nil
	}
	ids, err := h.judge.Since(ctx, s.person, away, maxNotes)
	for _, id := range ids {
		s.noted(id)
	}
	return err
}

// slot waits until the hub asks the database less than atOnce times at once.
func (h *Hub) slot(ctx context.Context) (free func(), err error) {
	select {
	case h.slots <- struct{}{}:
		return func() { <-h.slots }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("waiting to judge a change: %w", ctx.Err())
	}
}

// tell sends c to every replica, this one included.
func (h *Hub) tell(ctx context.Context, c change) error {
	payload, err := c.payload()
	if err != nil {
		return err
	}
	if _, err := h.db.ExecContext(ctx, `SELECT pg_notify($1, $2)`, Channel, payload); err != nil {
		return fmt.Errorf("telling the replicas: %w", err)
	}
	return nil
}
