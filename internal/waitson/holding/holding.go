// Package holding is whose a waiting request is by hand (#3710): somebody took
// it, or was handed it, and until they answer it or put it back it waits on
// them. It keeps the changes and the reminders, and says who a request waits on
// given both.
//
// It grants nothing. Whoever has a request had to be allowed to decide it when
// they took it, and is asked again when they decide.
//
// Who may read what is kept here, and why nobody else can:
//
//   - The holder, who changed it and when: whoever reads the request itself,
//     and never a person of an external persona, who reads no address of
//     somebody who works here. Every read goes through the request's own rule
//     (approval.Reads, accessreq's list of those who may answer); this package
//     is given ids and serves no route.
//   - The note of a hand-over: the person it is handed to, in their notice, and
//     whoever may decide the request, with its history. It is in no log and no
//     audit record.
//   - The reminders: whoever may decide the request, as the time of the last.
package holding

import (
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/waitson"
)

// The kinds of waiting item that somebody can take: a person decides them by a
// rule others share. What is written to one person (feedback on their item, a
// mention, a fix they are asked to confirm) is theirs alone to answer.
const (
	KindApproval      = "approval"
	KindAccessRequest = "access_request"
)

// The settings of Settings > Approvals about requests that wait on a person,
// for an installation that set none.
const (
	DefaultRemindDays = 2
	DefaultShowDays   = 5
)

// Every is how long a person who was reminded of a request is not reminded of
// it again by hand, whoever asks.
const Every = 24 * time.Hour

const day = 24 * time.Hour

// Days are the two periods, in days. 0 is never.
type Days struct {
	// Remind is after how many days a person is reminded once.
	Remind int
	// Show is after how many days the others see the request as well.
	Show int
}

// State is whose a request is by hand, as it is kept.
type State struct {
	// Seq is the number of its last change, 0 for a request nobody changed.
	Seq int
	// Holder has the request, "" for nobody. Why is what the last change was
	// (Change.What), By who made it, and At when.
	Holder, Why, By string
	At              time.Time
	// Reminded is when each person was last reminded, by address in lower case.
	Reminded map[string]time.Time
}

// Asked is a request as far as who it waits on.
type Asked struct {
	// On is who it waits on by the rules, and Since from when.
	On    waitson.On
	Since time.Time
	// Group is the queue of those who may answer it, as the reader is told it.
	Group string
	State State
	// May reports whether a person may answer it now. One who may not has it no
	// more: that is worked out on every read.
	May func(email string) bool
	// All is everybody who may answer it now.
	All func() []string
}

// HeldBy is who has the request by hand and may still answer it, "" for nobody.
func (a Asked) HeldBy() string {
	if a.State.Holder == "" || !a.May(a.State.Holder) {
		return ""
	}
	return a.State.Holder
}

// Waits is who the request waits on, whoever reads it, and since when. The
// rules say whose it is first. Once somebody took it or was handed it, it is
// theirs, and without them the group's: when they put it back, and as soon as
// they may no longer answer it.
func (a Asked) Waits() (on waitson.On, since time.Time) {
	at := a.State.At
	switch {
	case a.State.Seq == 0:
		return a.On, a.Since
	case a.HeldBy() == "":
		return waitson.InQueue(a.Group), at
	}
	return waitson.On{People: []string{a.State.Holder}, Why: a.State.Why, By: a.State.By, At: &at}, at
}

// Reading is one reading of who requests wait on.
type Reading struct {
	Now time.Time
	// Show is Days.Show.
	Show int
}

// On is who a request waits on, as reader is told. For the person it waits on
// it is theirs and in no queue. For the others who may answer it, one that was
// taken, handed over or left too long is in their queue as well.
func (r Reading) On(reader string, a Asked) waitson.On {
	on, since := a.Waits()
	if len(on.People) == 0 || on.Is(reader) {
		return on
	}
	if waited := int(r.Now.Sub(since) / day); r.Show > 0 && waited >= r.Show {
		on.Days = waited
	}
	if on.ByHand() || on.Days > 0 {
		on.Queue = a.Group
	}
	on.RemindedAt = r.Reminded(on.People, a.State)
	return on
}

// Reminded is when people were last reminded, nil once they can be again.
func (r Reading) Reminded(people []string, s State) *time.Time {
	var last time.Time
	for _, p := range people {
		if at := s.Reminded[strings.ToLower(p)]; at.After(last) {
			last = at
		}
	}
	if last.IsZero() || r.Now.Sub(last) >= Every {
		return nil
	}
	return &last
}
