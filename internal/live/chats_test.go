package live

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestWhoIsToldOfAChat(t *testing.T) {
	gather = 3 * settle
	t.Cleanup(func() { gather = time.Second })
	w := newWorld(t)
	w.set(w.shut, "sam@example.com p1", true)
	w.set(w.shut, "sam@example.com cht_1", true)
	dana := w.open(t, "dana@example.com", "s1", "watch=chat:p1&watch=chat:cht_1")
	list := w.open(t, "kim@example.com", "s2", "")
	sam := w.open(t, "sam@example.com", "s3", "watch=chat:p1&watch=chat:cht_1")

	// A project's chat: whoever opens it, at once where it is shown.
	before := time.Now()
	w.hub.told(change{Chat: "p1"})
	dana.want(Event{Kind: KindChat, ID: "p1"})
	assert.Less(t, time.Since(before), gather, "who has it open does not wait")
	w.hub.told(change{Chat: "p1"})
	list.want(Event{Kind: KindChat, ID: "p1"})
	dana.want(Event{Kind: KindChat, ID: "p1"})
	list.quiet()
	sam.quiet()

	// A chat between people: its people alone are asked about.
	judged := w.judged.Load()
	w.hub.told(change{Chat: "cht_1", People: []string{"dana@example.com", "gone@example.com"}})
	dana.want(Event{Kind: KindChat, ID: "cht_1"})
	list.quiet()
	sam.quiet()
	assert.Equal(t, judged+1, w.judged.Load())
	// One who is named and may not any longer is told nothing.
	w.hub.told(change{Chat: "cht_1", People: []string{"sam@example.com"}})
	sam.quiet()
	sam.mu.Lock()
	assert.NotContains(t, sam.raw.String(), "chat", "nothing says that something was left out")
	sam.mu.Unlock()
}

func TestWhoWritesIsToldToWhoReads(t *testing.T) {
	w := newWorld(t)
	w.set(w.shut, "sam@example.com p1", true)
	dana := w.open(t, "dana@example.com", "s1", "watch=chat:p1")
	kim := w.open(t, "kim@example.com", "s2", "watch=chat:p1")
	list := w.open(t, "kim@example.com", "s3", "")
	sam := w.open(t, "sam@example.com", "s4", "watch=chat:p1")
	w.hub.told(change{Chat: "p1", Writes: "dana@example.com"})
	kim.want(Event{Kind: KindChatWriting, ID: "p1"})
	for _, p := range []*page{dana, list, sam} {
		p.quiet()
	}
	assert.Equal(t, []string{"dana@example.com"}, w.hub.In("p1"))
	assert.Empty(t, w.hub.In("p2"))

	// Who sent the message is told of as well, and no longer writes.
	w.hub.told(change{Chat: "p1", Writes: "dana@example.com", Stops: true})
	kim.want(Event{Kind: KindChatWriting, ID: "p1"})
	assert.Empty(t, w.hub.In("p1"))
	w.hub.told(change{Chat: "p2", Writes: "dana@example.com", Stops: true})
	assert.Empty(t, w.hub.In("p2"))
}

func TestWhoStoppedWritingIsForgotten(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := New(nil, "")
		h.told(change{Chat: "p1", Writes: "dana@example.com"})
		time.Sleep(writesFor / 2)
		h.told(change{Chat: "p1", Writes: "kim@example.com"})
		assert.Equal(t, []string{"dana@example.com", "kim@example.com"}, h.In("p1"))
		time.Sleep(writesFor/2 + time.Second)
		assert.Equal(t, []string{"kim@example.com"}, h.In("p1"))
		time.Sleep(writesFor)
		assert.Empty(t, h.In("p1"))
		assert.Empty(t, h.writing)

		for i := range maxWriting {
			h.told(change{Chat: fmt.Sprint(i), Writes: "dana@example.com"})
		}
		h.told(change{Chat: "one more", Writes: "dana@example.com"})
		assert.Empty(t, h.In("one more"))
		time.Sleep(writesFor + time.Second)
		h.told(change{Chat: "one more", Writes: "dana@example.com"})
		assert.NotEmpty(t, h.In("one more"))
		assert.Len(t, h.writing, 1)
	})
}

func TestMoreChatsThanAStreamHoldsAreReadAgain(t *testing.T) {
	w := newWorld(t)
	p := w.open(t, "dana@example.com", "s1", "watch=chat:p0")
	w.hub.mu.Lock()
	for s := range w.hub.all() {
		for i := range maxChats + 1 {
			s.chatChanged(fmt.Sprint("c", i))
		}
		s.chatChanged("p0")
	}
	w.hub.mu.Unlock()
	p.want(Event{Kind: KindAgain})
}
