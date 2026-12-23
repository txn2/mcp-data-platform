package sitebranch

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// FactCopied is the site a copy was made from, on the audit row of its create.
const FactCopied = "copy_of"

// SiteCopyRequest asks for a separate site that starts as a copy of another
// (#3256).
type SiteCopyRequest struct {
	Original    string
	Name        string
	Description string
	// From is the environment whose release is copied: prod or dev. Empty is
	// prod, and dev for a site whose prod has no release.
	From string
	// Changes reads the files put in place of the copied ones and the paths
	// left out. It is called once the caller is known to be able to copy the
	// site; nil changes nothing.
	Changes func(ctx context.Context) (files []sitesvc.InputFile, remove []string, err error)
}

// The parts of a site a copy leaves with the original.
const (
	LeftDomains      = "domains"
	LeftAccess       = "access"
	LeftApplications = "applications"
)

// LeftOut is one thing the original has that its copy does not.
type LeftOut struct {
	What  string   `json:"what" enums:"domains,access,applications" example:"domains"`
	Names []string `json:"names" example:"www.example.com"`
}

// CopiedFrom is what a copy started from.
type CopiedFrom struct {
	Site        string `json:"site" example:"autumn-fair"`
	Environment string `json:"environment" example:"prod"`
	Release     int    `json:"release" example:"12"`
}

// SiteCopied is a new site made from a copy.
type SiteCopied struct {
	*site.Site
	// Release is the one its dev serves.
	Release int    `json:"release" example:"1"`
	Address string `json:"address"`
	// Files is how many files dev serves, and Folders the folders copied.
	Files      int        `json:"files" example:"148"`
	Folders    Folders    `json:"folders"`
	CopiedFrom CopiedFrom `json:"copied_from"`
	NotCopied  []LeftOut  `json:"not_copied"`
}

// AuditFacts names both sites on the audit row of a create.
func (c *SiteCopied) AuditFacts() map[string]any {
	return map[string]any{factSite: c.Name, FactCopied: c.CopiedFrom.Site, "start_release": c.CopiedFrom.Release}
}

// WithoutApplications is c for a reader who may not open applications.
func (c *SiteCopied) WithoutApplications() *SiteCopied {
	out := *c
	out.NotCopied = slices.DeleteFunc(slices.Clone(c.NotCopied), func(l LeftOut) bool { return l.What == LeftApplications })
	return &out
}

// CopySite makes a separate site from a copy of another, for someone who
// manages the other, and owned by them: the files of the release an
// environment serves as release 1 of the new site's dev, and the resource
// folders with each environment's own. Every folder is checked as though the
// caller were adding it, before anything is made. Nothing else is copied, and
// a copy that fails part way leaves no site.
func (s *Service) CopySite(ctx context.Context, actor sitesvc.Actor, req SiteCopyRequest) (*SiteCopied, error) {
	orig, err := s.copyable(ctx, actor, req.Original)
	if err != nil {
		return nil, err
	}
	from, err := copyFrom(orig, req.From)
	if err != nil {
		return nil, err
	}
	if err := s.mayMount(ctx, orig); err != nil {
		return nil, err
	}
	left, err := s.leftOut(ctx, actor, orig)
	if err != nil {
		return nil, err
	}
	d := &duplicate{svc: s, actor: actor, orig: orig, from: from}
	if req.Changes != nil {
		if d.files, d.remove, err = req.Changes(ctx); err != nil {
			return nil, err
		}
	}
	made, err := s.Sites.Create(ctx, actor, req.Name, req.Description)
	if err != nil {
		return nil, err
	}
	out, err := d.fill(ctx, made)
	if err != nil {
		s.undo(ctx, made.ID)
		return nil, refusal(err)
	}
	out.NotCopied = left
	return out, nil
}

// copyable is the site a copy starts from. Someone who can open none of it is
// answered as for a site that is not there.
func (s *Service) copyable(ctx context.Context, actor sitesvc.Actor, ref string) (*site.Site, error) {
	orig, err := s.Sites.Find(ctx, ref)
	if err != nil {
		return nil, err
	}
	denied := s.manages(ctx, actor, orig, "Copying "+orig.Name)
	if denied == nil {
		return orig, nil
	}
	open, err := s.Sites.OpenableEnvironments(ctx, actor, orig)
	if err != nil {
		return nil, err
	}
	if len(open) == 0 {
		return nil, site.ErrNotFound
	}
	return nil, denied
}

// copyFrom is the environment whose release is copied, and the release.
func copyFrom(orig *site.Site, asked string) (CopiedFrom, error) {
	from, _ := site.CanonicalEnvironment(cmp.Or(strings.TrimSpace(asked), site.EnvProd))
	served := func(name string) int {
		if env := orig.Environment(name); env != nil {
			return env.Release
		}
		return 0
	}
	if from != site.EnvProd && from != site.EnvDev {
		return CopiedFrom{}, refused("from %q: a copy starts from prod or dev", asked)
	}
	if strings.TrimSpace(asked) == "" && served(from) == 0 {
		from = site.EnvDev
	}
	if served(from) == 0 {
		return CopiedFrom{}, refused("%s of %s has no release to copy", from, orig.Name)
	}
	return CopiedFrom{Site: orig.Name, Environment: from, Release: served(from)}, nil
}

// mayMount refuses a copy of a site with a folder, its own or an
// environment's, that the caller could not add to a site themselves.
func (s *Service) mayMount(ctx context.Context, orig *site.Site) error {
	mounts := slices.Clone(orig.Media)
	for _, e := range orig.Environments {
		mounts = append(mounts, e.Media...)
	}
	if len(mounts) > 0 && (s.Sites.MediaFolders == nil || s.Sites.MediaStore == nil) {
		return refused("this deployment cannot mount media: it has no managed-resource library")
	}
	for _, m := range mounts {
		if err := s.Sites.MediaFolders.CheckFolder(ctx, m); err != nil {
			return &sitesvc.RefusedError{Err: sitesvc.ErrNoFolder, Msg: fmt.Sprintf(
				"You can't read the folder %q in the %s library, which %s serves at %s. Ask its owner for access, then try again. No site was created.",
				m.Folder, m.Scope, orig.Name, m.Prefix)}
		}
	}
	return nil
}

// leftOut is what the original has that a copy does not.
func (s *Service) leftOut(ctx context.Context, actor sitesvc.Actor, orig *site.Site) ([]LeftOut, error) {
	domains, err := s.Sites.Store.SiteDomains(ctx, orig.ID)
	if err != nil {
		return nil, err
	}
	hosts := make([]string, 0, len(domains))
	for _, d := range domains {
		hosts = append(hosts, d.Hostname)
	}
	access, err := s.accessOf(ctx, actor, orig)
	if err != nil {
		return nil, err
	}
	var apps []string
	for _, a := range site.ApplicationsOf(orig.Environments) {
		apps = append(apps, fmt.Sprintf("%s (%s)", a.Name, strings.Join(a.Environments, ", ")))
	}
	out := []LeftOut{}
	for _, l := range []LeftOut{{LeftDomains, hosts}, {LeftAccess, access}, {LeftApplications, apps}} {
		if len(l.Names) > 0 {
			out = append(out, l)
		}
	}
	return out, nil
}

// accessOf is who a site is shared with, as its managers read it.
func (s *Service) accessOf(ctx context.Context, actor sitesvc.Actor, orig *site.Site) ([]string, error) {
	grants, err := s.Sites.Store.Grants(ctx, orig.ID)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(grants))
	for _, g := range grants {
		if g.Email != "" {
			names = append(names, g.Email)
			continue
		}
		names = append(names, "everyone with the persona "+g.Persona)
	}
	if s.TeamNames == nil {
		return names, nil
	}
	teams, err := s.TeamNames(ctx, actor, orig.ID)
	return append(names, teams...), err
}

// duplicate is one copy being made.
type duplicate struct {
	svc    *Service
	actor  sitesvc.Actor
	orig   *site.Site
	from   CopiedFrom
	files  []sitesvc.InputFile
	remove []string
}

// fill gives a new site the folders and the files.
func (d *duplicate) fill(ctx context.Context, made *site.Site) (*SiteCopied, error) {
	sites := d.svc.Sites
	if err := d.folders(ctx, made); err != nil {
		return nil, err
	}
	st, err := sites.Find(ctx, made.ID)
	if err != nil {
		return nil, err
	}
	rel, err := d.release(ctx, st)
	if err != nil {
		return nil, err
	}
	if st, err = sites.Find(ctx, made.ID); err != nil {
		return nil, err
	}
	return &SiteCopied{
		Site: st, Release: rel.Number, Address: sites.Address(ctx, st, site.EnvDev), Files: rel.FileCount,
		Folders: foldersOf(st), CopiedFrom: d.from,
	}, nil
}

// folders gives the copy the original's environments, in their order and with
// none of their settings, its folders, and each environment's own.
func (d *duplicate) folders(ctx context.Context, made *site.Site) error {
	sites, after := d.svc.Sites, site.EnvDev
	for _, e := range d.orig.Environments {
		if made.Environment(e.Name) != nil {
			continue
		}
		if _, err := sites.SetEnvironment(ctx, d.actor, made.ID, e.Name, sitesvc.EnvironmentChange{Place: &site.Place{After: after}}); err != nil {
			return err
		}
		after = e.Name
	}
	if len(d.orig.Media) > 0 {
		if _, err := sites.Update(ctx, d.actor, made.ID, sitesvc.UpdateRequest{Media: &d.orig.Media}); err != nil {
			return err
		}
	}
	for _, e := range d.orig.Environments {
		if len(e.Media) == 0 {
			continue
		}
		if err := sites.MediaStore.SetEnvironmentMedia(ctx, site.EnvironmentRef{SiteID: made.ID, Name: e.Name}, e.Media, nil, d.actor.Email); err != nil {
			return err
		}
	}
	return nil
}

// release is the release the copy's dev serves: the copied one, or the one the
// files given make over it.
func (d *duplicate) release(ctx context.Context, made *site.Site) (*site.Release, error) {
	note := fmt.Sprintf("Copied from %s release %d of %s", d.from.Environment, d.from.Release, d.orig.Name)
	first, err := d.svc.copyRelease(ctx, d.orig, made, d.from.Release, stamp{source: "copy of " + d.orig.Name, note: note, actor: d.actor.Email})
	if err != nil {
		return nil, err
	}
	if len(d.files)+len(d.remove) > 0 {
		pub, err := d.svc.Sites.Publish(ctx, d.actor, sitesvc.PublishRequest{
			Site: made.ID, Base: first.Number, Files: d.files, Remove: d.remove, Source: first.Source, Note: note + ", with files changed",
		})
		if err != nil {
			return nil, err
		}
		if !pub.Unchanged {
			return pub.Release, nil
		}
	}
	d.svc.published(ctx, made.Name, first, d.actor)
	return first, nil
}
