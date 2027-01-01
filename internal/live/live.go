// Package live tells an open portal page that something changed, over one event
// stream for each browser (#3601).
//
// The database says what changed: triggers (migration 000447) send a NOTIFY on
// Channel in the transaction of the change, whoever makes it, and the Hub of every
// replica receives it. The Hub hands it to the streams it may concern, and each
// stream asks, as the person it belongs to, whether they may know of it. What it
// sends is an Event: a kind and an id. The page then reads what is new through the
// routes it always used, which judge the reader again and are the only thing that
// shows a text.
//
// Nothing here is needed for a page to be right. A page that has no stream, or lost
// one, reads at an interval.
//
// Rules, each held by a test:
//
//   - An event holds no text, title, name or address.
//   - Nothing says that something was left out: no number, no count, no refusal of
//     a watched item that the person cannot open.
//   - Whether a person may know of a change is judged when it is sent, never when
//     the stream was opened.
//   - A stream ends with its session: the cookie's end, a sign-out on any replica,
//     and every judge.Interval the portal's own authentication and gate again.
package live

import (
	"encoding/json"
	"fmt"
)

// Channel is the NOTIFY channel of migration 000447, and of what replicas say to
// each other.
const Channel = "portal_live"

// Kinds of events.
const (
	// KindReady says that the stream is open: what changes from now on is told.
	KindReady = "ready"
	// KindAgain says that changes may have been missed, of whatever kind.
	KindAgain = "again"
	// KindInbox says that the person's Inbox changed.
	KindInbox = "inbox"
	// KindDiscussion says that what is said about ID changed. ID is what the page
	// watches, such as knowledge_page:k1.
	KindDiscussion = "discussion"
	// KindAlert says that the desktop app should alert to the notification ID.
	KindAlert = "alert"
	// KindChat says that the chat ID changed: what was said in it, or what the
	// reader read of it in another window.
	KindChat = "chat"
	// KindChatWriting says that who is writing in the chat ID changed.
	KindChatWriting = "chat_writing"
	// KindTest asks the desktop app for the alert that a person sends themselves.
	KindTest = "test"
)

// Event is everything a stream says of a change.
type Event struct {
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`
}

// change is one NOTIFY. It stays between the replicas: the address and the thread
// are how a stream is found and judged, and are never sent on.
type change struct {
	// To is whose Inbox changed, or who sent themselves a test.
	To string `json:"to,omitempty"`
	// Note is a notification that is new, which their Inbox shows in WaitMS.
	Note   int64 `json:"note,omitempty"`
	WaitMS int64 `json:"wait_ms,omitempty"`
	// On is what something was said about, and Thread where.
	On     string `json:"on,omitempty"`
	Thread string `json:"thread,omitempty"`
	// Ended is the session that was signed out of.
	Ended string `json:"ended,omitempty"`
	// Test asks the open apps of To for a test alert, and Heard is the answer of
	// one of them, By the computer it runs on.
	Test  string `json:"test,omitempty"`
	Heard string `json:"heard,omitempty"`
	By    string `json:"by,omitempty"`
	// Chat is a chat that changed. People are who may know of it, by address: the
	// people of a chat between people, or whose reading of a chat changed. Without
	// them it is a project's, which each stream is judged for. With Writes, one of
	// its people is writing in it, or with Stops was until now.
	Chat   string   `json:"chat,omitempty"`
	People []string `json:"people,omitempty"`
	Writes string   `json:"writes,omitempty"`
	Stops  bool     `json:"stops,omitempty"`
}

func (c change) payload() (string, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("writing what changed: %w", err)
	}
	return string(b), nil
}
