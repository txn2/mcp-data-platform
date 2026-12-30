// Package waitson is who something in the Inbox waits on (#3600): one or more
// people by name, or a queue any one of a group answers. It says who is asked
// and grants nothing: who may decide is each kind's own rule.
package waitson

import (
	"slices"
	"strings"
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
)

// Administrators is the queue of every administrator.
const Administrators = "administrators"

// On is who something waits on: people, or a queue when there are none.
type On struct {
	// People are the addresses of those who are asked, empty for a queue.
	People []string `json:"people" example:"dana@example.com"`
	// Why is named, asked, owner or queue.
	Why string `json:"why" example:"owner"`
	// Owned is what an owner owns: site, application, automation, file, asset,
	// collection or prompt.
	Owned string `json:"owned,omitempty" example:"site"`
	// Queue is administrators, or the personas any one of whose people may
	// answer, with a comma between two.
	Queue string `json:"queue,omitempty" example:"administrators"`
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
