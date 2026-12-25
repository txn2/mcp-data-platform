package basedon

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
)

// CodeNewer names a decision about a version that is not the current one in
// the answer's type.
const CodeNewer = "newer-version"

// NewerError refuses a decision that names the version it was made on when
// another one is current: an approval, a publication or a promotion of what
// nobody has looked at.
type NewerError struct {
	// Of is what has versions, and Noun what one is called: "version" when
	// empty, or "release".
	Of, Noun string
	// Asked is the version that was looked at, and Current the one there is.
	Asked, Current int
	// By made the current one, at At. Both are empty when that is not known.
	By string
	At time.Time
	// Stays is a sentence on what was done before the refusal and stays.
	// Empty is a decision that changed nothing, and says so.
	Stays string
	// Says takes the place of the usual sentence.
	Says string
}

func (e *NewerError) Error() string {
	if e.Says != "" {
		return e.Says
	}
	noun := e.Noun
	if noun == "" {
		noun = "version"
	}
	return fmt.Sprintf("%s has %s %d now, and you looked at %s %d. Look at %s %d first. %s",
		e.Of, noun, e.Current, noun, e.Asked, noun, e.Current, cmp.Or(e.Stays, "Nothing was changed."))
}

// Newer is the 409 body of a NewerError.
type Newer struct {
	httpjson.ProblemDetail
	// Version is the one that was sent, and LatestVersion the current one.
	Version       int        `json:"version" example:"5"`
	LatestVersion int        `json:"latest_version" example:"6"`
	ChangedBy     string     `json:"changed_by,omitempty" example:"dana@example.com"`
	ChangedAt     *time.Time `json:"changed_at,omitempty"`
}

// Current is nil when asked is current or names none, as a caller that never
// said what it looked at sends, and what refuses the decision otherwise. A
// store calls it as it calls Check: holding whatever keeps a second writer out
// until its own write is done.
func Current(asked int, now NewerError) error {
	if asked == 0 || asked == now.Current {
		return nil
	}
	now.Asked = asked
	return &now
}

// Staying is err, a refusal that came after a part of the work was done. The
// answer to a NewerError is made of that error alone, so it is the one that
// says what stays; any other error is nil and false.
func Staying(err error, stays string) (late *NewerError, ok bool) {
	newer, ok := errors.AsType[*NewerError](err)
	if !ok {
		return nil, false
	}
	said := *newer
	said.Stays = stays
	return &said, true
}

func (e *NewerError) write(w http.ResponseWriter) {
	out := Newer{ProblemDetail: httpjson.Problem(http.StatusConflict, e.Error()), Version: e.Asked, LatestVersion: e.Current, ChangedBy: e.By}
	out.Type = httpjson.ProblemTypePrefix + CodeNewer
	if !e.At.IsZero() {
		out.ChangedAt = &e.At
	}
	httpjson.WriteProblem(w, http.StatusConflict, out)
}
