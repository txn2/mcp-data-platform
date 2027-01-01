package live

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"
)

const (
	// maxNotes and maxThreads are how much a stream holds until it is sent. Past
	// that its page is told to read again.
	maxNotes   = 50
	maxThreads = 20
	// judgeWithin is how long a judgment may take.
	judgeWithin = 10 * time.Second
)

// stream is one open connection. What happened is noted by the hub, which waits
// for nothing, and judged and sent by the stream's own goroutine.
type stream struct {
	person, session string
	watch           []string
	// app says that the page runs in the desktop app, on the computer named so.
	app      bool
	computer string

	// wake has room for one: what is noted while the stream sends is taken by the
	// next turn.
	wake chan struct{}
	end  chan struct{}
	once sync.Once

	mu sync.Mutex
	pending
}

// pending is what was noted and not sent.
type pending struct {
	again, inbox bool
	items        map[string]map[string]struct{}
	notes        map[int64]struct{}
	tests        []string
	// chats are those that changed, and writing those in which somebody writes.
	chats, writing map[string]struct{}
}

func newStream() *stream {
	return &stream{wake: make(chan struct{}, 1), end: make(chan struct{}), pending: pending{}.empty()}
}

func (pending) empty() pending {
	return pending{
		items: map[string]map[string]struct{}{}, notes: map[int64]struct{}{},
		chats: map[string]struct{}{}, writing: map[string]struct{}{},
	}
}

func (s *stream) finish() { s.once.Do(func() { close(s.end) }) }

// note changes what is pending and wakes the stream.
func (s *stream) note(change func(p *pending)) {
	s.mu.Lock()
	change(&s.pending)
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *stream) missed()       { s.note(func(p *pending) { p.again = true }) }
func (s *stream) inboxChanged() { s.note(func(p *pending) { p.inbox = true }) }

func (s *stream) said(item, thread string) {
	s.note(func(p *pending) {
		if p.items[item] == nil {
			p.items[item] = map[string]struct{}{}
		}
		if len(p.items[item]) >= maxThreads {
			p.again = true
			return
		}
		p.items[item][thread] = struct{}{}
	})
}

func (s *stream) noted(id int64) {
	s.note(func(p *pending) {
		if len(p.notes) >= maxNotes {
			p.again = true
			return
		}
		p.notes[id] = struct{}{}
	})
}

func (s *stream) testAsked(id string) {
	s.note(func(p *pending) { p.tests = append(p.tests, id) })
}

// take is what is pending, which is then nothing.
func (s *stream) take() pending {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.pending
	s.pending = p.empty()
	return p
}

// eventsOf is what the person may know of p, asked with the context of their own
// request. An error is no answer: whoever asks ends the stream, and its page reads
// everything when it is back.
func (h *Hub) eventsOf(ctx context.Context, s *stream, p pending) ([]Event, error) {
	ctx, cancel := context.WithTimeout(ctx, judgeWithin)
	defer cancel()
	var out []Event
	if p.again {
		out = append(out, Event{Kind: KindAgain})
	}
	alerts, inbox, err := h.judgeNotes(ctx, s, p)
	if err != nil {
		return nil, err
	}
	if inbox {
		out = append(out, Event{Kind: KindInbox})
	}
	items, err := h.judgeItems(ctx, p.items)
	if err != nil {
		return nil, err
	}
	chats, err := h.judgeChats(ctx, p)
	if err != nil {
		return nil, err
	}
	out = append(append(append(out, items...), chats...), alerts...)
	for _, id := range p.tests {
		out = append(out, Event{Kind: KindTest, ID: id})
	}
	return out, nil
}

// judgeNotes says whether the Inbox has anything new, and which of the
// notifications the desktop app alerts to, the oldest first.
func (h *Hub) judgeNotes(ctx context.Context, s *stream, p pending) (alerts []Event, inbox bool, err error) {
	inbox = p.inbox
	for _, id := range slices.Sorted(maps.Keys(p.notes)) {
		free, err := h.slot(ctx)
		if err != nil {
			return nil, false, err
		}
		shown, alert, err := h.judge.Note(ctx, s.person, id, s.app)
		free()
		if err != nil {
			return nil, false, fmt.Errorf("judging a notification: %w", err)
		}
		inbox = inbox || shown
		if shown && alert && s.app {
			alerts = append(alerts, Event{Kind: KindAlert, ID: strconv.FormatInt(id, 10)})
		}
	}
	return alerts, inbox, nil
}

func (h *Hub) judgeItems(ctx context.Context, items map[string]map[string]struct{}) ([]Event, error) {
	var out []Event
	for _, item := range slices.Sorted(maps.Keys(items)) {
		free, err := h.slot(ctx)
		if err != nil {
			return nil, err
		}
		may, err := h.judge.Discussion(ctx, item, slices.Sorted(maps.Keys(items[item])))
		free()
		if err != nil {
			return nil, fmt.Errorf("judging a discussion: %w", err)
		}
		if may {
			out = append(out, Event{Kind: KindDiscussion, ID: item})
		}
	}
	return out, nil
}
