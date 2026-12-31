// Package waitson is who something in the Inbox waits on (#3600): one or more
// people by name, or a queue any one of a group answers. It says who is asked
// and grants nothing: who may decide is each kind's own rule.
package waitson

import (
	"slices"
	"strings"
	"time"
)

// Why it waits on somebody.
const (
	// Named is a request that names the person to decide it.
	Named = "named"
	// Asked is the person's own request, which they may decide.
	Asked = "asked"
	// Owner is the owner of what it is about.
	Owner = "owner"
	// Queue is nobody in particular.
	Queue = "queue"
	// Taken is the person's who took it for themselves (#3710).
	Taken = "taken"
	// Handed is the person's whom somebody handed it to (#3710).
	Handed = "handed"
)

const (
	// Administrators is the queue of every administrator.
	Administrators = "administrators"
	// Approvers is the queue of the people a request names, and of an item's
	// owner, for one of them who is no administrator: what they may answer and
	// somebody else has (#3710).
	Approvers = "approvers"
)

// On is who something waits on: people, or a queue when there are none.
type On struct {
	// People are the addresses of those who are asked, empty for a queue.
	People []string `json:"people" example:"dana@example.com"`
	// Why is named, asked, owner, queue, taken or handed.
	Why string `json:"why" example:"owner"`
	// Owned is what an owner owns: site, application, automation, file, asset,
	// collection or prompt.
	Owned string `json:"owned,omitempty" example:"site"`
	// Queue is administrators, or the personas any one of whose people may
	// answer, with a comma between two. What somebody took or was handed, and
	// what waited too long on a person, has both: it is in the queue for the
	// others who may answer it (#3710).
	Queue string `json:"queue,omitempty" example:"administrators"`
	// By is who took it or handed it over, and At since when it is theirs.
	By string     `json:"by,omitempty" example:"sam@example.com"`
	At *time.Time `json:"at,omitempty"`
	// Days is how many days it has waited on them, for the others and only when
	// that is longer than Settings allow.
	Days int `json:"days,omitempty" example:"5"`
	// RemindedAt is when they were last reminded, for the others and only while
	// they cannot be reminded again.
	RemindedAt *time.Time `json:"reminded_at,omitempty"`
}

// ByName is something that waits on people.
func ByName(why, owned string, people ...string) On {
	return On{People: people, Why: why, Owned: owned}
}

// InQueue is something that waits on nobody in particular: the personas named,
// or the administrators for none.
func InQueue(personas ...string) On {
	if len(personas) == 0 {
		personas = []string{Administrators}
	}
	return On{People: []string{}, Why: Queue, Queue: strings.Join(personas, ", ")}
}

// Is reports whether it waits on the person with the address by name.
func (o On) Is(email string) bool {
	return email != "" && slices.ContainsFunc(o.People, func(p string) bool { return strings.EqualFold(p, email) })
}

// ByHand reports whether it is somebody's because they took it or were handed
// it.
func (o On) ByHand() bool { return o.Why == Taken || o.Why == Handed }

// Say is who a request waits on, as the agent of the person with the address
// reads it, and where the person opens it: "" for what is not known.
func Say(on *On, email, url string) string {
	var said []string
	if on != nil {
		said = append(said, on.say(email))
	}
	if url != "" {
		said = append(said, "The request opens at "+url)
	}
	return strings.Join(said, " ")
}

func (o On) say(email string) string {
	switch {
	case o.Is(email):
		return "It waits on the person you work for: give them the link."
	case len(o.People) > 0:
		return "It waits on " + strings.Join(o.People, " or ") + "."
	case o.Queue == Administrators:
		return "It waits on the administrators: any one of them decides it."
	case o.Queue != "":
		return "It waits on a group, " + o.Queue + ": any one of them decides it."
	}
	return "It waits on somebody else who may decide it."
}

// Told is o as a person who may not see who works here is told it: their own
// address when they are asked, and nobody else's.
func (o On) Told(email string) On {
	out := On{People: []string{}, Why: o.Why, Owned: o.Owned, Queue: o.Queue}
	if o.Is(email) {
		out.People = []string{email}
	}
	return out
}
