package sitehttp

import (
	"context"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteaccount"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/siteundo"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// MovedRelease is what a promote or a rollback did, and how to take it back.
type MovedRelease struct {
	*sitesvc.Promoted
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// GrantAnswer is a grant as stored, and how to take it back.
type GrantAnswer struct {
	*siteaccount.Result
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// was is a site before a change.
type was struct {
	id    string
	state *siteundo.State
}

// about is what a change of the description and the owner touches: the access
// of both owners changes with it.
func (b was) about(after *site.Site) siteundo.Touched {
	out := siteundo.Touched{About: []string{siteundo.Description, siteundo.Owner}}
	if b.state != nil {
		out.People = []string{b.state.About[siteundo.Owner], site.NormalizeEmail(after.OwnerEmail)}
	}
	return out
}

// before reads the site a change is about to be made to.
func (a *portalAPI) before(r *http.Request) was {
	if a.d.Runtime.Undo == nil {
		return was{}
	}
	st, err := a.svc().Find(r.Context(), r.PathValue(paramSite))
	if err != nil {
		return was{}
	}
	return was{id: st.ID, state: a.d.Runtime.Undo.Read(r.Context(), st.ID)}
}

// wayBack takes back what changed since before.
func (a *portalAPI) wayBack(ctx context.Context, c *caller, b was, about siteundo.Touched) *undo.Ticket {
	if b.state == nil {
		return nil
	}
	return a.d.Runtime.Undo.Changed(ctx, c.actor, b.id, b.state, about)
}

// managed is the site a change that names a version is made to. Someone who
// does not manage it is told so by the change itself.
func (a *portalAPI) managed(ctx context.Context, c *caller, ref string) (*site.Site, bool) {
	if _, sent := basedon.Version(ctx); !sent {
		return nil, false
	}
	st, err := a.svc().Find(ctx, ref)
	if err != nil || a.svc().MayEdit(ctx, c.actor, st) != nil {
		return nil, false
	}
	return st, true
}

// unchangedSite refuses to save the description or the owner over a change
// made since the page was opened (#3380).
func (a *portalAPI) unchangedSite(ctx context.Context, c *caller, ref string) error {
	st, ok := a.managed(ctx, c, ref)
	if !ok {
		return nil
	}
	by, at := a.lastChange(ctx, st.ID)
	return basedon.Check(ctx, st.Version(), by, at)
}

// lastChange is who last changed a site's own settings.
func (a *portalAPI) lastChange(ctx context.Context, siteID string) (by string, at time.Time) {
	if a.d.Runtime.History == nil {
		return "", time.Time{}
	}
	return a.d.Runtime.History.LastSetting(ctx, siteID)
}

// unchangedEnvironment refuses to save a setting of an environment over a
// change made since the page was opened (#3382).
func (a *portalAPI) unchangedEnvironment(ctx context.Context, c *caller, ref, name string) error {
	st, ok := a.managed(ctx, c, ref)
	if !ok {
		return nil
	}
	name, _ = site.CanonicalEnvironment(name)
	e := st.Environment(name)
	if e == nil {
		return nil
	}
	return basedon.Check(ctx, e.Version(), e.UpdatedBy, e.UpdatedAt)
}
