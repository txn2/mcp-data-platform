// Package teamgrant is the record of a site grant to a project's team and
// how a person stands on that team for the site's access check (#2910). It
// is a leaf so the site store reads it and the projects layer installs the
// team reader without either importing the other.
package teamgrant

import (
	"context"
	"slices"
	"sync/atomic"
	"time"

	"github.com/txn2/mcp-data-platform/internal/site"
)

// Grant is access to a site for the team of a project the site is linked
// to. A view grant opens the private environments it names (none is every
// one) to everyone on the team. A manage grant manages the site through each
// Lead and Member the team names by address, and opens every private
// environment to everyone else on the team.
type Grant struct {
	ProjectID    string    `json:"project_id" example:"prj_7c1f..."`
	Level        string    `json:"level" example:"manage"`
	Environments []string  `json:"environments"`
	GrantedBy    string    `json:"granted_by" example:"jane@example.com"`
	CreatedAt    time.Time `json:"created_at"`
}

// Opens reports whether a team grant opens env to the team.
func (g *Grant) Opens(env string) bool {
	return g.Level == site.LevelManage || len(g.Environments) == 0 || slices.Contains(g.Environments, env)
}

// Standing is how one person stands on a project's team, read fresh on every
// request so that a change to the team applies on their next one.
type Standing struct {
	// ByEmail and ByPersona say how the team reaches them: by their address,
	// or through a persona they hold.
	ByEmail   bool
	ByPersona bool
	// Manages is a Lead or Member the team names by address, the only people
	// a manage team grant manages the site through.
	Manages bool
	// Role is theirs on the project: lead, member or viewer.
	Role string
}

// Teams reads project teams for site access. The projects layer installs it
// (Install); with none installed, no team grant opens anything.
type Teams interface {
	Standing(ctx context.Context, projectID, email, persona string) (Standing, error)
}

var installed atomic.Pointer[holder]

type holder struct{ t Teams }

// Install sets the team reader every access check reads.
func Install(t Teams) { installed.Store(&holder{t: t}) }

// StandingOf is how a person stands on a project's team, the zero standing
// when no reader is installed or it fails: a team grant fails closed.
func StandingOf(ctx context.Context, projectID, email, persona string) Standing {
	h := installed.Load()
	if h == nil || h.t == nil {
		return Standing{}
	}
	st, err := h.t.Standing(ctx, projectID, site.NormalizeEmail(email), persona)
	if err != nil {
		return Standing{}
	}
	return st
}
