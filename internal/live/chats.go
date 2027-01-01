package live

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"
)

// Chats (#3602, #3603). A change of a chat between people goes to the streams of its
// people alone, and one of a project's chat to every stream, each of which is then
// judged. A stream is told which chat changed, never what was said or by whom.

const (
	// WatchChat starts what a page with a chat open watches: chat:cht_1.
	WatchChat = "chat:"
	// maxChats is how many changed chats a stream holds until they are told of.
	maxChats = 50
	// writesFor is how long somebody writes after they last said so.
	writesFor = 6 * time.Second
	// maxWriting is how many chats a replica keeps who writes in.
	maxWriting = 10_000
)

// The times of chats. A test shortens them.
var (
	// gather is how long the changes of chats that no open page shows are joined: a
	// list of chats may be late by that, and a talk may not.
	gather = time.Second
	// hereEvery is how often a replica says whose pages are open.
	hereEvery = 30 * time.Second
)

// chatted notes a chat that changed, or that somebody writes in. The caller holds mu.
func (h *Hub) chatted(c change) {
	if c.Writes != "" {
		h.writes(c)
		return
	}
	if len(c.People) == 0 {
		for s := range h.all() {
			s.chatChanged(c.Chat)
		}
		return
	}
	for _, person := range c.People {
		for _, s := range of(h.streams, person) {
			s.chatChanged(c.Chat)
		}
	}
}

// chatChanged notes a chat for the stream: at once where its page shows it, and
// joined with others where it does not.
func (s *stream) chatChanged(chat string) {
	shown := slices.Contains(s.watch, WatchChat+chat)
	s.mu.Lock()
	first := len(s.chats) == 0
	if len(s.chats) >= maxChats {
		s.again = true
	} else {
		s.chats[chat] = struct{}{}
	}
	s.mu.Unlock()
	switch {
	case shown:
		s.rouse()
	case first:
		time.AfterFunc(gather, s.rouse)
	}
}

// rouse wakes the stream.
func (s *stream) rouse() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// writes keeps who writes, and tells who has the chat open. The caller holds mu.
func (h *Hub) writes(c change) {
	if c.Stops {
		delete(h.writing[c.Chat], c.Writes)
	} else if !h.keepsWriter(c.Chat, c.Writes) {
		return
	}
	for _, s := range of(h.watchers, WatchChat+c.Chat) {
		if s.person != c.Writes {
			s.note(func(p *pending) { p.writing[c.Chat] = struct{}{} })
		}
	}
}

// keepsWriter keeps that person writes in chat, unless too many do. The caller holds mu.
func (h *Hub) keepsWriter(chat, person string) bool {
	now := time.Now()
	in := h.writing[chat]
	if in == nil {
		if len(h.writing) >= maxWriting {
			h.forgetWriters(now)
		}
		if len(h.writing) >= maxWriting {
			return false
		}
		in = map[string]time.Time{}
		h.writing[chat] = in
	}
	in[person] = now.Add(writesFor)
	return true
}

// forgetWriters drops those who stopped. The caller holds mu.
func (h *Hub) forgetWriters(now time.Time) {
	for chat, in := range h.writing {
		maps.DeleteFunc(in, func(_ string, until time.Time) bool { return now.After(until) })
		if len(in) == 0 {
			delete(h.writing, chat)
		}
	}
}

// Say tells every replica that person writes in chat.
func (h *Hub) Say(ctx context.Context, chat, person string) error {
	return h.tell(ctx, change{Chat: chat, Writes: person})
}

// Stop tells every replica that person no longer writes in chat.
func (h *Hub) Stop(ctx context.Context, chat, person string) error {
	return h.tell(ctx, change{Chat: chat, Writes: person, Stops: true})
}

// In is who writes in chat now, by address.
func (h *Hub) In(chat string) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	maps.DeleteFunc(h.writing[chat], func(_ string, until time.Time) bool { return now.After(until) })
	out := slices.Sorted(maps.Keys(h.writing[chat]))
	if len(out) == 0 {
		delete(h.writing, chat)
	}
	return out
}

// judgeChats is the chats that changed or are written in, those the person opens.
func (h *Hub) judgeChats(ctx context.Context, p pending) ([]Event, error) {
	var out []Event
	for _, of := range []struct {
		kind  string
		chats map[string]struct{}
	}{{KindChat, p.chats}, {KindChatWriting, p.writing}} {
		for _, chat := range slices.Sorted(maps.Keys(of.chats)) {
			may, err := h.judgeChat(ctx, chat)
			if err != nil {
				return nil, err
			}
			if may {
				out = append(out, Event{Kind: of.kind, ID: chat})
			}
		}
	}
	return out, nil
}

func (h *Hub) judgeChat(ctx context.Context, chat string) (bool, error) {
	free, err := h.slot(ctx)
	if err != nil {
		return false, err
	}
	defer free()
	may, err := h.judge.Chat(ctx, chat)
	if err != nil {
		return false, fmt.Errorf("judging a chat: %w", err)
	}
	return may, nil
}

const hereSQL = `INSERT INTO portal_here (email, seen_at) SELECT LEFT(e, 320), NOW() FROM unnest($1::TEXT[]) e
	ON CONFLICT (email) DO UPDATE SET seen_at = NOW()`

// sayAllHere says whose pages are open on this replica.
func (h *Hub) sayAllHere(ctx context.Context) error {
	h.mu.Lock()
	people := slices.Collect(maps.Keys(h.streams))
	h.mu.Unlock()
	return h.sayHere(ctx, people...)
}

// sayHere says that people have the portal open. Who has no address is in no chat.
func (h *Hub) sayHere(ctx context.Context, people ...string) error {
	people = slices.DeleteFunc(people, func(p string) bool { return !strings.Contains(p, "@") })
	if len(people) == 0 {
		return nil
	}
	slices.Sort(people) // in one order, so that two replicas do not wait for each other
	ctx, cancel := context.WithTimeout(ctx, judgeWithin)
	defer cancel()
	if _, err := h.db.ExecContext(ctx, hereSQL, pq.Array(people)); err != nil {
		return fmt.Errorf("saving who has the portal open: %w", err)
	}
	return nil
}
