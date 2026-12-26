package sitebranch

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// ReleaseRequest asks to release a branch into its original.
type ReleaseRequest struct {
	Branch string
	// Release is the branch's release to release, 0 for the one its dev
	// serves.
	Release int
	Note    string
}

// Released is a branch released into its original.
type Released struct {
	Branch        string `json:"branch"`
	BranchRelease int    `json:"branch_release" example:"18"`
	Original      string `json:"original"`
	// Release is the original's release it became, served in the original's
	// dev and nowhere else until it is promoted.
	Release     int    `json:"release" example:"87"`
	Environment string `json:"environment" example:"dev"`
	Address     string `json:"address"`
	Status      string `json:"status" example:"released"`
}

// AuditFacts names both sites on the audit row of a tool call.
func (r *Released) AuditFacts() map[string]any {
	return map[string]any{factSite: r.Branch, "release": r.BranchRelease, FactOriginal: r.Original, "original_release": r.Release}
}

// Release makes a release of a branch a release of its original, with the same
// files and the branch's redirects, in the original's dev. It needs manage
// access to both. The original keeps its name, domains, grants, folders and
// application membership, and its other environments serve what they served.
func (s *Service) Release(ctx context.Context, actor sitesvc.Actor, req ReleaseRequest) (*Released, error) {
	st, err := s.open(ctx, actor, req.Branch)
	if err != nil {
		return nil, err
	}
	orig, err := s.Sites.Find(ctx, st.Branch.OriginalID)
	if err != nil {
		return nil, err
	}
	if err := s.manages(ctx, actor, orig, "Releasing into "+orig.Name); err != nil {
		return nil, err
	}
	number := req.Release
	if number == 0 {
		if number = devRelease(st); number == 0 {
			return nil, refused("%s has no release yet: publish to it first", st.Name)
		}
	}
	if _, err := releaseNote(req.Note, st.Name, number); err != nil {
		return nil, err
	}
	if number, err = s.withChosen(ctx, actor, st, number); err != nil {
		return nil, err
	}
	note, err := releaseNote(req.Note, st.Name, number)
	if err != nil {
		return nil, err
	}
	rel, err := s.into(ctx, actor, landing{branch: st, original: orig, number: number, note: note})
	if err != nil {
		return nil, refusal(err)
	}
	s.published(ctx, orig.Name, rel, actor)
	return &Released{
		Branch: st.Name, BranchRelease: number, Original: orig.Name, Release: rel.Number,
		Environment: site.EnvDev, Address: s.Sites.Address(ctx, orig, site.EnvDev), Status: site.BranchReleased,
	}, nil
}

// landing is one release of a branch on its way into the original, with the
// note the original's release carries.
type landing struct {
	branch, original *site.Site
	number           int
	note             string
}

// into copies a branch's release into its original and records it there,
// ending the branch in the same transaction.
func (s *Service) into(ctx context.Context, actor sitesvc.Actor, l landing) (*site.Release, error) {
	st, orig, number := l.branch, l.original, l.number
	c, done, err := s.copying(ctx, st, orig)
	if err != nil {
		return nil, err
	}
	defer done()
	rel, err := c.release(number)
	if err != nil {
		return nil, err
	}
	named := fmt.Sprintf("%s release %d", st.Name, number)
	rel.Source, rel.Note, rel.CreatedBy = "branch "+named, l.note, actor.Email
	move := &site.Pointer{
		SiteID: orig.ID, Environment: site.EnvDev, After: devRelease(orig), Action: site.ActionBranch, Actor: actor.Email, Detail: named,
	}
	if move.Render, err = c.content(rel); err != nil {
		return nil, err
	}
	if err := s.Store.ReleaseBranch(c.ctx, st.ID, number, rel, move); err != nil {
		return nil, err
	}
	return rel, nil
}

func devRelease(st *site.Site) int {
	if env := st.Environment(site.EnvDev); env != nil {
		return env.Release
	}
	return 0
}

// releaseNote is the note of the original's release: what the person wrote,
// then the branch and its release.
func releaseNote(written, branch string, number int) (string, error) {
	note := fmt.Sprintf("From branch %s, release %d", branch, number)
	if written = strings.TrimSpace(written); written != "" {
		note = written + "\n\n" + note
	}
	if n := utf8.RuneCountInString(note); n > site.MaxNote {
		return "", refused("The note has %d characters with the name and release of the branch. It can have at most %d.", n, site.MaxNote)
	}
	return note, nil
}
