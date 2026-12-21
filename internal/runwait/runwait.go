// Package runwait is the vocabulary of a run that waits: it gave up its worker
// and holds what it would send (#2438), or needs a version of a file approved
// before it reads it (#2439), until somebody decides the request it filed. The run record, the store, the worker, the
// tools and the portal all spell it one way.
package runwait

import "fmt"

// The status names that something is waited on, never what kind of thing.
const (
	// StatusWaiting is open: the run has stopped and waits on its request.
	StatusWaiting = "waiting"
	// The four ways a waiting run ends, by what came of its request.
	// StatusApproved is one whose approval started the run that continues it.
	StatusApproved  = "approved"
	StatusDeclined  = "declined"
	StatusWithdrawn = "withdrawn"
	StatusExpired   = "expired"

	// TriggerApproval marks a run an approval started: it sends what the run
	// it continues recorded, or runs that script again.
	TriggerApproval = "approval"
)

// Counts is what a run whose writes a policy planned (#2438) worked out it
// would send, and what it sent: counts of calls to connections and no more, so
// everyone who may see the run may see them.
type Counts struct {
	// Calls and Items are what the run planned itself: what it waits for, or
	// what it went on to send under every policy's limit.
	Calls int `json:"calls,omitempty" example:"5"`
	Items int `json:"items,omitempty" example:"2500"`
	// Approved is how many calls the approval that started the run was for.
	Approved int `json:"approved,omitempty" example:"5"`
	// Sent and SentItems are what went out.
	Sent      int `json:"sent" example:"5"`
	SentItems int `json:"sent_items" example:"2500"`
}

// File is a version of a stored file the run asked to have approved before it
// read it (#2439).
type File struct {
	Reference string `json:"reference" example:"mcp:resource:8c1f0b7ad1e24b6c9a53e2f7c6d4b8a1"`
	Name      string `json:"name" example:"locations.csv"`
	Version   int    `json:"version" example:"7"`
	// Approved is whether it was when the run asked: a run stops at the first
	// that is not.
	Approved bool `json:"approved" example:"true"`
}

// AnsweredStatus reports whether status is how a run that waited ended.
func AnsweredStatus(status string) bool {
	switch status {
	case StatusApproved, StatusDeclined, StatusWithdrawn, StatusExpired:
		return true
	}
	return false
}

// AnsweredText says what a run that waited came to, "" for any other status.
// files are the versions it asked about: one it stopped for is what it waited
// on, and otherwise it was its plan.
func AnsweredText(status string, files []File) string {
	if n := len(files); n > 0 && !files[n-1].Approved {
		return fileText(status, fmt.Sprintf("version %d of %s", files[n-1].Version, files[n-1].Name))
	}
	switch status {
	case StatusWaiting:
		return "The run worked out what it would send and is waiting for approval. Nothing it planned has been sent."
	case StatusApproved:
		return "What the run planned was approved, and another run sent it."
	case StatusDeclined:
		return "What the run planned was declined. None of it was sent."
	case StatusWithdrawn:
		return "The request for what the run planned was withdrawn. None of it was sent."
	case StatusExpired:
		return "Nobody decided what the run planned in time. None of it was sent."
	}
	return ""
}

// fileText is AnsweredText for a run that waited on what, a file's version.
func fileText(status, what string) string {
	switch status {
	case StatusWaiting:
		return "The run needs " + what + " approved, and is waiting for it. It wrote nothing."
	case StatusApproved:
		return "The run waited for " + what + ", which was approved, and another run started in its place."
	case StatusDeclined:
		return "The run waited for " + what + ", which was declined. It wrote nothing."
	case StatusWithdrawn:
		return "The request the run waited on, for " + what + ", was withdrawn. It wrote nothing."
	case StatusExpired:
		return "Nobody decided " + what + " in time. The run wrote nothing."
	}
	return ""
}
