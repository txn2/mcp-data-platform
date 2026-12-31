package appsvc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/persondecide"
)

// The moves an agent makes into an environment only people release into,
// which a person decides (#2968).
const (
	MoveRelease  = "release"
	MovePromote  = application.MovePromote
	MoveRollback = application.MoveRollback
)

// MoveKeyPrefix is what every application move's key starts with.
const MoveKeyPrefix = "app_move:"

// MoveApprovals is where a person's approval of an agent's move is read and
// where a request for one is filed (#2968). Nil refuses an agent's move as
// before: a person makes it in the portal.
type MoveApprovals interface {
	// MoveApproved reports whether a request for exactly the move is
	// approved.
	MoveApproved(ctx context.Context, appID, stamp string) bool
	// FileMove files the request a person decides the move by in the
	// portal's Approvals, with the agent's reason, and returns its id.
	FileMove(ctx context.Context, actor application.Actor, m Move, reason string) (*persondecide.Request, error)
}

// Move is an agent's move of one release into one environment, as the person
// is asked about it.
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
	// Stamp names the move; Key and the approval are read by it.
	Stamp string
}

// Key names the move exactly.
func (m Move) Key() string { return MoveKeyPrefix + m.Stamp }

// Question is what the person is asked.
func (m Move) Question() string {
	var b strings.Builder
	switch m.Action {
	case MovePromote:
		fmt.Fprintf(&b, "An agent asks to promote release %d of application %s from %s to %s, which runs release %d now.", m.Release, m.App, m.From, m.Environment, m.Running)
	case MoveRollback:
		fmt.Fprintf(&b, "An agent asks to roll environment %s of application %s back from release %d to release %d%s.", m.Environment, m.App, m.Running, m.Release, application.Called(m.Name))
		fmt.Fprintf(&b, " An approval is for this one move: if %s runs another release by then, or the rollback would go to another one, nothing is rolled back and a new approval is needed.", m.Environment)
	default:
		fmt.Fprintf(&b, "An agent asks to make release %d of application %s, which %s would then run in place of release %d.", m.Release, m.App, m.Environment, m.Running)
		if m.Detail != "" {
			fmt.Fprintf(&b, " It pins %s.", m.Detail)
		}
	}
	if m.Migrations > 0 && m.Action != MoveRollback {
		fmt.Fprintf(&b, " Its schema holds migrations up to version %d, applied in %s first.", m.Migrations, m.Environment)
	}
	return b.String()
}

// stamp names m exactly.
func (m Move) stamp() string {
	sum := sha256.Sum256([]byte(strings.Join([]string{
		m.AppID, m.Action, m.From, m.Environment, strconv.Itoa(m.Release), strconv.Itoa(m.Running), strconv.Itoa(m.Migrations), m.Detail,
		m.Since.UTC().Format(time.RFC3339Nano),
	}, "\x00")))
	return hex.EncodeToString(sum[:])
}

// MoveWaitingError is an agent's move that waits on a person. It is still
// ErrApprovalRequired to every surface that cannot ask one.
type MoveWaitingError struct {
	Move Move
	err  error
}

func (e *MoveWaitingError) Error() string { return e.err.Error() }

// Unwrap is the refusal a surface with no person to ask answers with.
func (e *MoveWaitingError) Unwrap() error { return e.err }

// Waiting is the move, which is how internal/persondecide asks the person.
func (e *MoveWaitingError) Waiting() persondecide.Move { return e.Move }

// How a person's decision let an agent's move go ahead, as the move records
// it (decided_by).
const (
	DecidedByElicitation = "elicitation"
	DecidedByApproval    = "approval"
)

// gate lets actor's move into target go ahead: anyone's but an agent's into
// an environment only people release into, and an agent's once the person
// accepted exactly it in their client (actor.Decided) or approved a request
// for it. It returns how a person decided it, "" when no decision was needed.
// Otherwise the refusal, a *MoveWaitingError where a person can be asked.
func (s *Service) gate(ctx context.Context, actor application.Actor, a *application.Application, target *application.Environment, m Move) (string, error) {
	err := approved(actor, a, target)
	if err == nil || s.MoveApprovals == nil {
		return "", err
	}
	m.AppID, m.App, m.Environment, m.Running = a.ID, a.Name, target.Name, target.Release
	m.Since = target.UpdatedAt
	if m.Action == MoveRelease {
		m.Release = s.nextRelease(ctx, a)
	}
	m.Stamp = m.stamp()
	if actor.Decided == m.Key() {
		return DecidedByElicitation, nil
	}
	if s.MoveApprovals.MoveApproved(ctx, a.ID, m.Stamp) {
		return DecidedByApproval, nil
	}
	return "", &MoveWaitingError{Move: m, err: err}
}

// RequestMove files the request a person decides an agent's move by, when
// the agent's client cannot ask them.
func (s *Service) RequestMove(ctx context.Context, actor application.Actor, m Move, reason string) (*persondecide.Request, error) {
	if s.MoveApprovals == nil {
		return nil, errors.New("this deployment keeps no approvals, so a person makes this move in the portal")
	}
	return s.MoveApprovals.FileMove(ctx, actor, m, reason)
}

// nextRelease is the number a release of a would be recorded under now; 0
// when the releases cannot be read, which names no move a person approved.
func (s *Service) nextRelease(ctx context.Context, a *application.Application) int {
	rels, err := s.Store.Releases(ctx, a.ID)
	if err != nil {
		return 0
	}
	next := 1
	for _, r := range rels {
		next = max(next, r.Number+1)
	}
	return next
}

// pinsDetail is the versions a release pins, in the words the person reads.
func pinsDetail(pins []application.Pin) string {
	parts := make([]string, 0, len(pins))
	for _, p := range pins {
		parts = append(parts, fmt.Sprintf("%s %s at version %d", p.Kind, p.PartID, p.Version))
	}
	return strings.Join(parts, ", ")
}
