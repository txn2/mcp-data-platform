// Package appgate is where a move of an application's release waits on a
// person: what they are asked, whether they allowed it, and how their approval
// is used. An agent waits where only people release (#2968), and the owner of
// an application waits for an administrator to promote out of the first
// environment (#3753).
package appgate

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/persondecide"
)

// The moves a person decides.
const (
	Release  = "release"
	Promote  = application.MovePromote
	Rollback = application.MoveRollback
)

// KeyPrefix is what every application move's key starts with.
const KeyPrefix = "app_move:"

// Move is a move of one release into one environment that waits on a person,
// as they are asked about it: an agent's, or an owner's promotion.
type Move struct {
	AppID, App, Action, Environment string
	// From is the environment a promote copies the release from.
	From string
	// Release is the release the environment would run: for a release, the
	// number it will be recorded under; for a rollback, the one it goes back
	// to, and Name is what that one was called.
	Release int
	Name    string
	// Running is the release the environment runs now. A move decided
	// against one running release is not carried out against another.
	Running int
	// Migrations is the highest migration the release holds, which a promote
	// applies in the environment's schema; 0 for none.
	Migrations int
	// Detail is what else names the move exactly: for a release, the
	// versions it pins.
	Detail string
	// Since is when the environment last changed. An approval is for one move:
	// once made, the same move asked for again is a new question.
	Since time.Time
	// Asked is an owner's promotion, which an administrator decides whoever
	// asks (#3753), and Text then names the text of the migrations it applies,
	// which an owner can change after the approval.
	Asked   bool
	ByAgent bool
	Text    string
	// Stamp names the move; Key and the approval are read by it.
	Stamp string
}

// ForAdministrator reports whether an administrator decides the move, so that
// the person whose client asks for it is not the one to say yes.
func (m Move) ForAdministrator() bool { return m.Asked }

// asks is who asks, in the words of the question.
func (m Move) asks() string {
	if m.Asked && !m.ByAgent {
		return "The owner of the application asks"
	}
	return "An agent asks"
}

// Key names the move exactly.
func (m Move) Key() string { return KeyPrefix + m.Stamp }

// Question is what the person is asked.
func (m Move) Question() string {
	var b strings.Builder
	switch m.Action {
	case Promote:
		fmt.Fprintf(&b, "%s to promote release %d of application %s from %s to %s, which runs release %d now.", m.asks(), m.Release, m.App, m.From, m.Environment, m.Running)
		if m.Asked && m.Detail != "" {
			fmt.Fprintf(&b, " It moves %s.", m.Detail)
		}
	case Rollback:
		fmt.Fprintf(&b, "An agent asks to roll environment %s of application %s back from release %d to release %d%s.", m.Environment, m.App, m.Running, m.Release, application.Called(m.Name))
		fmt.Fprintf(&b, " An approval is for this one move: if %s runs another release by then, or the rollback would go to another one, nothing is rolled back and a new approval is needed.", m.Environment)
	default:
		fmt.Fprintf(&b, "An agent asks to make release %d of application %s, which %s would then run in place of release %d.", m.Release, m.App, m.Environment, m.Running)
		if m.Detail != "" {
			fmt.Fprintf(&b, " It pins %s.", m.Detail)
		}
	}
	if m.Migrations > 0 && m.Action != Rollback {
		fmt.Fprintf(&b, " Its schema holds migrations up to version %d, applied in %s first.", m.Migrations, m.Environment)
	}
	return b.String()
}

// stamp names m exactly.
func (m Move) stamp() string {
	parts := []string{
		m.AppID, m.Action, m.From, m.Environment, strconv.Itoa(m.Release), strconv.Itoa(m.Running), strconv.Itoa(m.Migrations), m.Detail,
		m.Since.UTC().Format(time.RFC3339Nano),
	}
	if m.Asked {
		parts = append(parts, "owner", m.Text)
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

// WaitingError is a move that waits on a person. It is still
// ErrApprovalRequired to every surface that cannot ask one.
type WaitingError struct {
	Move Move
	err  error
}

func (e *WaitingError) Error() string { return e.err.Error() }

// Unwrap is the refusal a surface with no person to ask answers with.
func (e *WaitingError) Unwrap() error { return e.err }

// Waiting is the move, which is how internal/persondecide asks the person.
func (e *WaitingError) Waiting() persondecide.Move { return e.Move }

// How a person's decision let an agent's move go ahead, as the move records
// it (decided_by).
const (
	DecidedByElicitation = "elicitation"
	DecidedByApproval    = "approval"
)
