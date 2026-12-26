// Package sitebranch is branches of a site (#2893): a separate site started
// from another one's files, worked on for as long as it takes, and released
// into the original as one release of the original's dev.
//
// A branch is an ordinary site with a site.Branch on its record. The store
// refuses every release and every move of one that was released or closed, in
// the transaction that would write it, so no publish path gets past the state
// and of two people releasing at once one succeeds.
package sitebranch

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// Store keeps branches: sitestore.Store.
type Store interface {
	StartBranch(ctx context.Context, siteID string, b *site.Branch) error
	Branches(ctx context.Context, originalID string) ([]site.BranchSummary, error)
	CloseBranch(ctx context.Context, siteID, actor string) error
	ReleaseBranch(ctx context.Context, siteID string, released int, r *site.Release, move *site.Pointer) error
	LeftGone(ctx context.Context, siteID string) ([]string, error)
	SetLeftGone(ctx context.Context, siteID, page string, gone bool) error
	ChosenRedirects(ctx context.Context, siteID string) (map[string]string, error)
	ChooseRedirects(ctx context.Context, siteID string, set map[string]string) (map[string]string, error)
	HoldUpload(ctx context.Context, siteID string) (*sitestore.Hold, error)
	ServedMedia(ctx context.Context, siteID, env string) ([]site.Mount, error)
}

// Service carries out the commands.
type Service struct {
	Sites *sitesvc.Service
	Store Store
	// TeamNames is the project teams a site is shared with, as the actor may
	// know them (#3256); nil names none.
	TeamNames func(ctx context.Context, actor sitesvc.Actor, siteID string) ([]string, error)
}

// What names the two sites on the audit row of a branch's write.
const (
	factSite = "site"
	// FactOriginal is the original.
	FactOriginal = "branch_of"
)

// StartRequest asks for a branch of a site.
type StartRequest struct {
	Original    string
	Name        string
	Description string
	// From is whose files it starts with: prod (the default), dev or empty.
	From string
}

// Started is a new branch.
type Started struct {
	*site.Site
	// Release is its first release, 0 for an empty branch.
	Release int    `json:"release"`
	Address string `json:"address"`
	// FoldersLeftOut are the folders the original serves that the branch does
	// not, since the person starting it cannot read them.
	FoldersLeftOut []string `json:"folders_left_out"`
}

// AuditFacts names both sites on the audit row of a tool call.
func (s *Started) AuditFacts() map[string]any {
	return map[string]any{factSite: s.Name, FactOriginal: s.Branch.Original, "start_release": s.Branch.StartRelease}
}

func refused(format string, args ...any) error {
	return &sitesvc.RefusedError{Msg: fmt.Sprintf(format, args...)}
}

// notAllowed is a refusal that says who can let the person through.
func notAllowed(format string, args ...any) error {
	return &sitesvc.RefusedError{Err: site.ErrNotAllowed, Msg: fmt.Sprintf(format, args...)}
}

// refusal is a store's answer a caller acts on in its own words, and any other
// error as it was.
func refusal(err error) error {
	if ended, ok := errors.AsType[*site.BranchEndedError](err); ok {
		return &sitesvc.RefusedError{Err: ended, Msg: ended.Error()}
	}
	for _, known := range []error{sitestore.ErrCleanupRunning, sitestore.ErrHoldExpired} {
		if errors.Is(err, known) {
			return &sitesvc.RefusedError{Err: known, Msg: known.Error()}
		}
	}
	return err
}

// Start makes a site that is a branch of another, for someone who manages the
// other, and owned by them. Its first release holds the files the original
// serves in prod or dev. The original's grants, domains and application
// membership are not copied.
func (s *Service) Start(ctx context.Context, actor sitesvc.Actor, req StartRequest) (*Started, error) {
	orig, err := s.branchable(ctx, actor, req.Original)
	if err != nil {
		return nil, err
	}
	from, start, err := startOf(orig, req.From)
	if err != nil {
		return nil, err
	}
	made, err := s.Sites.Create(ctx, actor, req.Name, req.Description)
	if err != nil {
		return nil, err
	}
	b := &site.Branch{OriginalID: orig.ID, Original: orig.Name, StartedFrom: from, StartRelease: start, CreatedBy: actor.Email}
	out, err := s.fill(ctx, actor, orig, made, b)
	if err != nil {
		s.undo(ctx, made.ID)
		return nil, refusal(err)
	}
	return out, nil
}

// undo removes a branch that could not be filled, so its name is free for the
// next try.
func (s *Service) undo(ctx context.Context, siteID string) {
	_ = s.Sites.Delete(context.WithoutCancel(ctx), sitesvc.Actor{Admin: true}, siteID)
}

// branchable is the site a branch starts from, for someone who manages it.
func (s *Service) branchable(ctx context.Context, actor sitesvc.Actor, ref string) (*site.Site, error) {
	orig, err := s.Sites.Find(ctx, ref)
	if err != nil {
		return nil, err
	}
	if err := s.managesNamed(ctx, actor, orig, "Starting a branch of "+orig.Name); err != nil {
		return nil, err
	}
	if b := orig.Branch; b != nil {
		return nil, refused("%s is itself a branch of %s, and a branch cannot be branched: start another branch of %s", orig.Name, b.Original, b.Original)
	}
	return orig, nil
}

// manages refuses someone who does not manage st, saying who to ask.
func (s *Service) manages(ctx context.Context, actor sitesvc.Actor, st *site.Site, doing string) error {
	p, err := s.Sites.PermissionsOf(ctx, actor, st)
	if err != nil {
		return err
	}
	if !p.Manage {
		return notAllowed("%s needs manage access to it. Ask its owner, %s.", doing, st.OwnerEmail)
	}
	return nil
}

// managesNamed is manages of a site the caller named themselves: that there is
// no such site, when they can open nothing of it. The original of a branch they
// manage is one the branch tells them of.
func (s *Service) managesNamed(ctx context.Context, actor sitesvc.Actor, st *site.Site, doing string) error {
	err := s.manages(ctx, actor, st, doing)
	if errors.Is(err, site.ErrNotAllowed) {
		return s.Sites.Denied(ctx, actor, st, err)
	}
	return err
}

// startOf is whose files a branch starts with and the original's release it
// is compared with from then on.
func startOf(orig *site.Site, asked string) (from string, release int, err error) {
	from, _ = site.CanonicalEnvironment(cmp.Or(strings.TrimSpace(asked), site.FromProd))
	served := func(name string) int {
		if env := orig.Environment(name); env != nil {
			return env.Release
		}
		return 0
	}
	switch from {
	case site.FromEmpty:
		return from, cmp.Or(served(site.EnvProd), served(site.EnvDev)), nil
	case site.FromProd, site.FromDev:
	default:
		return "", 0, refused("from %q: a branch starts from prod, dev or empty", asked)
	}
	if release = served(from); release == 0 {
		return "", 0, refused("%s of %s has no release to start from: start from %s", from, orig.Name, other(orig, from))
	}
	return from, release, nil
}

// other is what a branch can start from when from has no release.
func other(orig *site.Site, from string) string {
	if env := orig.Environment(site.EnvDev); from == site.FromProd && env != nil && env.Release != 0 {
		return "dev or empty"
	}
	return site.FromEmpty
}

// fill records made as a branch and gives it its folders and first release.
func (s *Service) fill(ctx context.Context, actor sitesvc.Actor, orig, made *site.Site, b *site.Branch) (*Started, error) {
	if err := s.Store.StartBranch(ctx, made.ID, b); err != nil {
		return nil, err
	}
	out := &Started{Site: made, FoldersLeftOut: []string{}}
	if b.StartedFrom != site.FromEmpty {
		var err error
		if out.FoldersLeftOut, err = s.copyFolders(ctx, actor, orig, made, b.StartedFrom); err != nil {
			return nil, err
		}
		if out.Site, err = s.Sites.Find(ctx, made.ID); err != nil {
			return nil, err
		}
		if out.Release, err = s.firstRelease(ctx, actor, orig, out.Site, b); err != nil {
			return nil, err
		}
	}
	st, err := s.Sites.Find(ctx, made.ID)
	if err != nil {
		return nil, err
	}
	out.Site, out.Address = st, s.Sites.Address(ctx, st, site.EnvDev)
	return out, nil
}

// copyFolders mounts on a branch the resource folders its original serves
// where it starts from, and names the ones left out: the branch's owner
// mounts what they could mount themselves, and nothing else.
func (s *Service) copyFolders(ctx context.Context, actor sitesvc.Actor, orig, made *site.Site, env string) ([]string, error) {
	left := []string{}
	served, err := s.Store.ServedMedia(ctx, orig.ID, env)
	if err != nil || len(served) == 0 {
		return left, err
	}
	kept := make([]site.Mount, 0, len(served))
	for _, m := range served {
		if s.Sites.MediaFolders == nil || s.Sites.MediaFolders.CheckFolder(ctx, m) != nil {
			left = append(left, m.Prefix)
			continue
		}
		kept = append(kept, m)
	}
	if len(kept) == 0 {
		return left, nil
	}
	_, err = s.Sites.Update(ctx, actor, made.ID, sitesvc.UpdateRequest{Media: &kept})
	return left, err
}

// firstRelease copies the release a branch starts from into it.
func (s *Service) firstRelease(ctx context.Context, actor sitesvc.Actor, orig, made *site.Site, b *site.Branch) (int, error) {
	rel, err := s.copyRelease(ctx, orig, made, b.StartRelease, stamp{
		source: "branch of " + orig.Name, actor: actor.Email,
		note: fmt.Sprintf("Started from %s release %d of %s", b.StartedFrom, b.StartRelease, orig.Name),
	})
	if err != nil {
		return 0, err
	}
	s.published(ctx, made.Name, rel, actor)
	return rel.Number, nil
}

// stamp is what a copied release records of where it came from.
type stamp struct{ source, note, actor string }

// copyRelease copies one of orig's releases into the dev of a new site. A
// failure removes the files it stored.
func (s *Service) copyRelease(ctx context.Context, orig, made *site.Site, number int, by stamp) (_ *site.Release, err error) {
	c, done, err := s.copying(ctx, orig, made)
	if err != nil {
		return nil, err
	}
	defer done()
	defer func() {
		if err != nil {
			c.discard()
		}
	}()
	rel, err := c.release(number)
	if err != nil {
		return nil, err
	}
	rel.Source, rel.Note, rel.CreatedBy = by.source, by.note, by.actor
	move := &site.Pointer{SiteID: made.ID, Environment: site.EnvDev, Action: site.ActionPublish, Actor: by.actor}
	if move.Render, err = c.content(rel); err != nil {
		return nil, err
	}
	return rel, s.Sites.Store.RecordRelease(c.ctx, rel, move)
}

// published tells what follows a publish that a release was recorded.
func (s *Service) published(ctx context.Context, name string, rel *site.Release, actor sitesvc.Actor) {
	s.Sites.AfterPublish.Call(ctx, rel, site.EnvDev, actor.Email)
	if s.Sites.Invalidate != nil {
		s.Sites.Invalidate(name)
	}
}

// List is a site's branches, for someone who manages it.
func (s *Service) List(ctx context.Context, actor sitesvc.Actor, ref string) ([]site.BranchSummary, error) {
	st, err := s.Sites.Find(ctx, ref)
	if err != nil {
		return nil, err
	}
	if err := s.Sites.MayEdit(ctx, actor, st); err != nil {
		return nil, err
	}
	return s.Store.Branches(ctx, st.ID)
}

// Closed is a branch ended without being released.
type Closed struct {
	Branch   string `json:"branch"`
	Original string `json:"original"`
	Status   string `json:"status" example:"closed"`
}

// AuditFacts names both sites on the audit row of a tool call.
func (c *Closed) AuditFacts() map[string]any {
	return map[string]any{factSite: c.Branch, FactOriginal: c.Original}
}

// Close ends a branch without releasing it, for someone who manages it. The
// original is not touched.
func (s *Service) Close(ctx context.Context, actor sitesvc.Actor, ref string) (*Closed, error) {
	st, err := s.open(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	if err := s.Store.CloseBranch(ctx, st.ID, actor.Email); err != nil {
		return nil, refusal(err)
	}
	return &Closed{Branch: st.Name, Original: st.Branch.Original, Status: site.BranchClosed}, nil
}

// open is an open branch, for someone who manages it.
func (s *Service) open(ctx context.Context, actor sitesvc.Actor, ref string) (*site.Site, error) {
	st, err := s.Sites.Find(ctx, ref)
	if err != nil {
		return nil, err
	}
	if err := s.Sites.MayEdit(ctx, actor, st); err != nil {
		return nil, err
	}
	if st.Branch == nil {
		return nil, refused("%s is not a branch of another site", st.Name)
	}
	return st, refusal(st.Branch.ReadOnly())
}
