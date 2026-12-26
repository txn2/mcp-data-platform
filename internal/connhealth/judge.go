package connhealth

import (
	"cmp"
	"slices"
	"time"

	"github.com/txn2/mcp-data-platform/internal/connstate"
)

// What a connection's row and page say of it, the worst first.
const (
	StateWaiting       = "waiting"        // a stored secret it sends has no value yet
	StateDown          = "down"           // it does not answer
	StateRefused       = "refused"        // it answers, and refuses the key or password
	StateSignIn        = "sign_in"        // somebody has to sign in, or sign in again
	StateNotRenewed    = "not_renewed"    // its sign-in was not renewed; that is tried again
	StateNoSchema      = "no_schema"      // the schema of a GraphQL connection was not read
	StateTrouble       = "trouble"        // it works, and its last health check found what needs attention
	StateNoDescription = "no_description" // an API with no description
	StateSignInUnknown = "sign_in_unknown"
	StateUnknown       = "unknown" // no call and no test was answered in the last day
	StateWorks         = "works"
)

// States is every state, the worst first.
var States = []string{
	StateWaiting, StateDown, StateRefused, StateSignIn, StateNotRenewed, StateNoSchema, StateTrouble,
	StateNoDescription, StateSignInUnknown, StateUnknown, StateWorks,
}

// AnswerStands is how long an answer says that a connection works.
const AnswerStands = 24 * time.Hour

// Rank orders states, the worst first.
func Rank(state string) int { return slices.Index(States, state) }

// NeedsAttention reports whether somebody has to act on a state. An API is used
// by its paths without a description, and not knowing is not a fault.
func NeedsAttention(state string) bool { return Rank(state) < Rank(StateNoDescription) }

// databaseHealthy is the status of a database nothing is wrong with
// (appdbhealth.StatusHealthy).
const databaseHealthy = "healthy"

// Problem is one thing to say of a connection.
type Problem struct {
	State string `json:"state" enums:"waiting,down,refused,sign_in,not_renewed,no_schema,trouble,no_description,sign_in_unknown,unknown,works"`
	// Reason is the cause: the message of a failed test, the service's word for
	// a refused sign-in, or one of never, http_401, http_502, http_503,
	// http_504, timeout, network_error, transport_error, credential_refused. Of
	// "trouble" it is the status of the database's health: warning or critical.
	Reason string     `json:"reason,omitempty" example:"dial tcp: lookup chat.example.com: no such host"`
	Since  *time.Time `json:"since,omitempty"`
}

// Facts are what is known of a connection.
type Facts struct {
	// WaitingFor names the stored secrets without a value.
	WaitingFor []string
	Record     Record
	// SavedAt is when its settings were last saved: what was found before says
	// nothing about it now.
	SavedAt time.Time
	// SignIn is nil for a connection nobody signs in to.
	SignIn *SignIn
	// NoSchema is true for a GraphQL connection without one, and SchemaError
	// why it was not read.
	NoSchema      bool
	SchemaError   string
	NoDescription bool
	// Database is what the last health check of an application database found,
	// nil for another connection and one not checked lately.
	Database *Database
}

// Database is how an application database stands, by the rule its health
// report and its alerts are judged by (#3584).
type Database struct {
	Status    string    `json:"status" enums:"healthy,warning,critical"`
	CheckedAt time.Time `json:"checked_at"`
}

// Judge is everything to say of a connection, the worst first. With no
// problem it is one entry: that it works, or that this is not known.
func Judge(f Facts, now time.Time) []Problem {
	out := []Problem{}
	add := func(is bool, p Problem) {
		if is {
			out = append(out, p)
		}
	}
	rec := f.Record
	if rec.FoundAt.Before(f.SavedAt) {
		rec.State = ""
	}
	add(len(f.WaitingFor) > 0, Problem{State: StateWaiting})
	add(rec.State == connstate.Unreachable, Problem{State: StateDown, Reason: rec.reason(), Since: &rec.FoundAt})
	add(rec.State == connstate.AuthFailed, Problem{State: StateRefused, Reason: rec.reason(), Since: &rec.FoundAt})
	if s := f.SignIn; s != nil {
		add(s.State == SignInNever, Problem{State: StateSignIn, Reason: SignInNever})
		add(s.State == SignInEnded, Problem{State: StateSignIn, Reason: s.Reason, Since: s.ChangedAt})
		add(s.State == SignInNotRenewed, Problem{State: StateNotRenewed, Reason: s.Reason, Since: s.ChangedAt})
	}
	add(f.NoSchema, Problem{State: StateNoSchema, Reason: f.SchemaError})
	if d := f.Database; d != nil {
		add(d.Status != databaseHealthy, Problem{State: StateTrouble, Reason: d.Status, Since: &d.CheckedAt})
	}
	add(f.NoDescription, Problem{State: StateNoDescription})
	add(f.SignIn != nil && f.SignIn.State == SignInUnknown, Problem{State: StateSignInUnknown})
	if len(out) > 0 {
		return out
	}
	if rec.State == connstate.Healthy && now.Sub(rec.AnsweredAt) <= AnswerStands {
		return []Problem{{State: StateWorks, Since: &rec.AnsweredAt}}
	}
	return []Problem{{State: StateUnknown}}
}

// reason is why the last call or test failed: a test says it in the client's
// own words, a call in one of connstate's.
func (r Record) reason() string {
	if r.Test != nil && !r.Test.OK && r.Test.At.Equal(r.FoundAt) {
		return cmp.Or(r.Test.Error, r.Test.Detail, r.Reason)
	}
	return r.Reason
}
