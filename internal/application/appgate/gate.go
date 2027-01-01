package appgate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/approval/apprmoves"
	"github.com/txn2/mcp-data-platform/internal/persondecide"
	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
)

type (
	// Approved is a move a person approved that was not made yet.
	Approved = apprmoves.Approved
	// Request is the request a move waits by.
	Request = persondecide.Request
)

// Approvals is where a person's approval of a move is read and used and where
// a request for one is filed.
type Approvals interface {
	// ApprovedMoves is the approvals of moves into an environment that were
	// not used, the latest first.
	ApprovedMoves(ctx context.Context, appID, env string) []Approved
	// UseMove takes the approval in the transaction that makes the move, and
	// fails when it was used.
	UseMove(ctx context.Context, tx *sql.Tx, id string) error
	// SettleMove withdraws the request that waits for a move into an
	// environment that moved without it.
	SettleMove(ctx context.Context, by, appID, env string, release int)
	// FileMove files the request a person decides the move by in the
	// portal's Approvals, with the reason given, and returns its id.
	FileMove(ctx context.Context, actor application.Actor, m Move, reason string) (*Request, error)
}

// Releases reads an application's releases.
type Releases interface {
	Release(ctx context.Context, applicationID string, number int) (*application.Release, error)
	Releases(ctx context.Context, applicationID string) ([]application.Release, error)
}

// Gate lets a move go ahead or answers what it waits for. Without Approvals an
// agent is refused as before: a person makes the move in the portal.
type Gate struct {
	Approvals Approvals
	Releases  Releases
	// Digest names the text of a's migrations through version upTo that run
	// in e.
	Digest func(ctx context.Context, a *application.Application, e *application.Environment, upTo int) (string, error)
}

// OnlyPeople refuses an agent's move into an environment only people release
// into (#2706, #2709, #2938). It is the one check every surface reaches: the
// tool, the portal API a platform-admin connection or a managed script calls,
// and anything added later.
func OnlyPeople(actor application.Actor, a *application.Application, target *application.Environment) error {
	if !actor.Agent || target.WhoMayRelease != releasepolicy.People {
		return nil
	}
	return fmt.Errorf("%w: only people release into environment %s of application %s, so an agent does not change what it runs or who may release there: a person "+
		"does, on the application's page in the portal (Applications > %s, Overview)",
		application.ErrApprovalRequired, target.Name, a.Name, a.Name)
}

// Pass lets actor's move into target go ahead: anyone's but an agent's into
// an environment only people release into, and an agent's once the person
// accepted exactly it in their client (actor.Decided) or approved a request
// for it. It returns how a person decided it, "" when no decision was needed.
// Otherwise the refusal, a *WaitingError where a person can be asked.
func (g Gate) Pass(ctx context.Context, actor application.Actor, a *application.Application, target *application.Environment, m Move) (string, error) {
	err := OnlyPeople(actor, a, target)
	if err == nil || g.Approvals == nil {
		return "", err
	}
	m.AppID, m.App, m.Environment, m.Running = a.ID, a.Name, target.Name, target.Release
	m.Since = target.UpdatedAt
	if m.Action == Release {
		m.Release = g.nextRelease(ctx, a)
	}
	m.Stamp = m.stamp()
	if actor.Decided == m.Key() {
		return DecidedByElicitation, nil
	}
	if g.approved(ctx, m) != nil {
		return DecidedByApproval, nil
	}
	return "", &WaitingError{Move: m, err: err}
}

// approved is the unused approval of exactly m, nil for none.
func (g Gate) approved(ctx context.Context, m Move) *Approved {
	for _, ok := range g.Approvals.ApprovedMoves(ctx, m.AppID, m.Environment) {
		if ok.Stamp == m.Stamp {
			return &ok
		}
	}
	return nil
}

// Ask files the request a person decides a move by: an agent's, when
// its client cannot ask them, and an owner's promotion.
func (g Gate) Ask(ctx context.Context, actor application.Actor, m Move, reason string) (*Request, error) {
	if g.Approvals == nil {
		return nil, errors.New("this deployment keeps no approvals, so a person makes this move in the portal")
	}
	return g.Approvals.FileMove(ctx, actor, m, reason)
}

// nextRelease is the number a release of a would be recorded under now; 0
// when the releases cannot be read, which names no move a person approved.
func (g Gate) nextRelease(ctx context.Context, a *application.Application) int {
	rels, err := g.Releases.Releases(ctx, a.ID)
	if err != nil {
		return 0
	}
	next := 1
	for _, r := range rels {
		next = max(next, r.Number+1)
	}
	return next
}

// PinsDetail is the versions a release pins, in the words the person reads.
func PinsDetail(pins []application.Pin) string {
	parts := make([]string, 0, len(pins))
	for _, p := range pins {
		parts = append(parts, fmt.Sprintf("%s %s at version %d", p.Kind, p.PartID, p.Version))
	}
	return strings.Join(parts, ", ")
}
