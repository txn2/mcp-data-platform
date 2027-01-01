package appgate

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/application"
)

// Promotion is a release that goes from one environment to the next. Asks is
// one that an administrator has to approve, whoever makes it.
type Promotion struct {
	From, To *application.Environment
	Release  *application.Release
	Asks     bool
}

// RunsIn is the environment that must still run the release when it moves, ""
// for one that was approved while it ran there and was replaced since.
func (p Promotion) RunsIn() string {
	if p.Release.Number != p.From.Release {
		return ""
	}
	return p.From.Name
}

// Leave is how a promotion was let through: how a person decided it, "" when
// nobody had to, with whose rights it is carried out, the text of the
// migrations that was approved, "" when none had to be, and how the approval
// is used.
type Leave struct {
	By    string
	Actor application.Actor
	Text  string
	Spend func(ctx context.Context, tx *sql.Tx) error
}

// Promote lets a promotion go ahead: an administrator's as Pass does, and an
// owner's with an approval of exactly this one, which is carried out with the
// rights of the administrator who gave it and used by the move itself. The
// answer in the owner's own client is no approval.
func (g Gate) Promote(ctx context.Context, actor application.Actor, a *application.Application, p Promotion) (Leave, error) {
	if !p.Asks {
		by, err := g.Pass(ctx, actor, a, p.To, Move{Action: Promote, From: p.From.Name, Release: p.Release.Number, Migrations: p.Release.MigrationVersion})
		return Leave{By: by, Actor: actor}, err
	}
	if g.Approvals == nil {
		return Leave{}, fmt.Errorf("putting a release into %s is for administrators, and this deployment keeps no requests they could approve: %w", p.To.Name, application.ErrNotAllowed)
	}
	m, err := g.asked(ctx, a, p)
	if err != nil {
		return Leave{}, err
	}
	m.ByAgent = actor.Agent
	ok := g.approved(ctx, m)
	if ok == nil {
		return Leave{}, &WaitingError{Move: m, err: fmt.Errorf("%w: an administrator approves what goes into "+
			"environment %s of application %s. %s",
			application.ErrApprovalRequired, p.To.Name, a.Name, application.OwnersPart(a))}
	}
	actor.Admin = true
	return Leave{By: DecidedByApproval, Actor: actor, Text: m.Text, Spend: func(ctx context.Context, tx *sql.Tx) error {
		return g.Approvals.UseMove(ctx, tx, ok.ID)
	}}, nil
}

// asked is the promotion as an administrator is asked about it: the release,
// what the target runs, the sites that move with it and the text of the
// migrations it applies. An approval holds for all of it.
func (g Gate) asked(ctx context.Context, a *application.Application, p Promotion) (Move, error) {
	m := Move{
		AppID: a.ID, App: a.Name, Action: Promote, Environment: p.To.Name, From: p.From.Name, Release: p.Release.Number,
		Running: p.To.Release, Migrations: p.Release.MigrationVersion, Since: p.To.UpdatedAt, Asked: true,
		Detail: sitesDetail(application.PinsCalling(a, p.Release.Pins, p.To.Name)),
	}
	if a.Schema != "" {
		text, err := g.Digest(ctx, a, p.To, p.Release.MigrationVersion)
		if err != nil {
			return Move{}, err
		}
		m.Text = text
	}
	m.Stamp = m.stamp()
	return m, nil
}

// sitesDetail is the sites a promotion moves, in the words the administrator
// reads.
func sitesDetail(pins []application.Pin) string {
	var parts []string
	for _, p := range pins {
		if p.Kind == application.KindSite {
			parts = append(parts, fmt.Sprintf("site %s to its release %d", p.PartID, p.Version))
		}
	}
	return strings.Join(parts, ", ")
}

// Earlier is the unused approval of p's promotion with release number, nil for
// none.
func (g Gate) Earlier(ctx context.Context, a *application.Application, p Promotion, number int) *Approved {
	if g.Approvals == nil || number == p.To.Release {
		return nil
	}
	rel, err := g.Releases.Release(ctx, a.ID, number)
	if err != nil {
		return nil
	}
	p.Release = rel
	m, err := g.asked(ctx, a, p)
	if err != nil {
		return nil
	}
	return g.approved(ctx, m)
}

// Ready is what the actor, the owner of a, may promote into env now because an
// administrator approved it, nil for nothing (#3753).
func (g Gate) Ready(ctx context.Context, actor application.Actor, a *application.Application, env string) *Approved {
	_, i, ok := a.EnvironmentNamed(env)
	if !ok || i < 1 || g.Approvals == nil {
		return nil
	}
	if asks, err := application.AsksToPromote(a, actor, i-1); err != nil || !asks {
		return nil
	}
	p := Promotion{From: &a.Environments[i-1], To: &a.Environments[i], Asks: true}
	seen := map[int]bool{}
	for _, m := range g.Approvals.ApprovedMoves(ctx, a.ID, env) {
		if m.Release == 0 || seen[m.Release] {
			continue
		}
		seen[m.Release] = true
		if ok := g.Earlier(ctx, a, p, m.Release); ok != nil {
			return ok
		}
	}
	return nil
}
