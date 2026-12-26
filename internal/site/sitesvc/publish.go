package sitesvc

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/releasefiles"
	"github.com/txn2/mcp-data-platform/internal/site/sitebuild"
	"github.com/txn2/mcp-data-platform/internal/site/sitepath"
	"github.com/txn2/mcp-data-platform/internal/site/siterender"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitetree"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// Publishing's bounds.
const (
	parallelUploads = 8
	// maxManifestDepth is how many derived releases may stand between a
	// release and one holding its whole file set: reading a file set walks
	// them, and a site can take thousands of patches.
	maxManifestDepth = 32
)

// InputFile is one file a publish was handed.
type InputFile = releasefiles.Input

// CleanPath is a file's path as the release keys it, or a refusal.
var CleanPath = sitepath.CleanPath

// contentTypeOf is the type a file is served as (site.ServedType).
var contentTypeOf = site.ServedType

// ObjectKey and Digest are sitepath's: where a stored file lives and what fixes
// a file set.
var (
	ObjectKey = sitepath.ObjectKey
	Digest    = sitepath.Digest
)

// basisOf reads what the environment serves now, an empty basis for none.
func (s *Service) basisOf(ctx context.Context, st *site.Site, env *site.Environment) (*releasefiles.Basis, error) {
	if env.Release == 0 {
		return releasefiles.NewBasis(nil, nil), nil
	}
	rel, err := s.Store.Release(ctx, st.ID, env.Release)
	if err != nil {
		return nil, err
	}
	output, err := s.Store.Files(ctx, rel.ID)
	if err != nil {
		return nil, err
	}
	if !rel.Rendered {
		return releasefiles.NewBasis(rel, output), nil
	}
	return s.renderedBasis(ctx, st.ID, rel, output)
}

// prepare checks a publish's files against the limits.
func (s *Service) prepare(req PublishRequest, base *releasefiles.Basis) (*releasefiles.Built, error) {
	return releasefiles.Prepare(releasefiles.Request{Files: req.Files, Remove: req.Remove, Overlay: req.Base != 0}, base, s.cfg().Limits())
}

// store writes each new file and its compressed variants, a few at a time, and
// skips any whose bytes the site already holds.
func (s *Service) store(ctx context.Context, siteID string, b *releasefiles.Built, base *releasefiles.Basis, req PublishRequest) ([]site.File, error) {
	files := make([]site.File, len(b.Inputs))
	var done atomic.Int64
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(parallelUploads)
	for i, in := range b.Inputs {
		g.Go(func() error {
			f, err := s.storeFile(ctx, siteID, in, base)
			if err != nil {
				return fmt.Errorf("storing %s: %w", in.Path, err)
			}
			files[i] = *f
			if req.Progress != nil {
				req.Progress(int(done.Add(1)), len(b.Inputs))
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err //nolint:wrapcheck // each goroutine says which file
	}
	return files, nil
}

func (s *Service) storeFile(ctx context.Context, siteID string, in InputFile, base *releasefiles.Basis) (*site.File, error) {
	contentType := contentTypeOf(in.Path)
	if f, ok := base.Reusable(in, contentType); ok {
		return &f, nil
	}
	if err := sitestore.HoldOf(ctx).Renew(ctx); err != nil {
		return nil, err
	}
	return releasefiles.Put(ctx, releasefiles.Place{Objects: s.Objects, Bucket: s.Bucket, Site: siteID}, in)
}

// PublishRequest is one publish.
type PublishRequest struct {
	Site        string
	Environment string
	Source      string
	Note        string
	Files       []InputFile
	// Base, when not 0, makes Files an overlay on that release, which must be
	// the one the default environment serves. Files it does not name carry over.
	Base int
	// First refuses Files once the environment has a release: they are its
	// first, and not in place of what somebody else published meanwhile.
	First bool
	// Remove is the paths taken out of Base.
	Remove []string
	// DryRun does everything but store a file or write a release.
	DryRun bool
	// Progress is told each time a file is stored, and Phase when the work
	// moves on; nil reports nothing.
	Progress func(done, total int)
	Phase    func(phase string)
}

// Published is what a publish answers.
type Published struct {
	Release *site.Release `json:"release"`
	Env     string        `json:"environment"`
	// Address is where the environment answers, "" before it has one.
	Address string `json:"address"`
	// Unchanged is true when the overlay changed nothing: no release was
	// written, and Release is the one the environment already serves.
	Unchanged bool `json:"unchanged,omitempty"`
	// OutputsChanged is how many served files a dry run would add, change or
	// remove.
	OutputsChanged int `json:"outputs_changed,omitempty"`
	// Outputs lists the first of them (#2920).
	Outputs *sitetree.Outputs `json:"outputs,omitempty"`
	// Builds is each compiled entry's report (#2783): its outputs' sizes and
	// their change from the release before, its largest inputs, the URLs it
	// loads at start, and any budget it exceeds.
	Builds []sitebuild.Report `json:"builds,omitempty"`
	// Warnings are what the source holds or reads to no effect (#2960).
	Warnings []siterender.Warning `json:"warnings,omitempty"`
	// Rules is the redirect and header rules published, against the release
	// served before (#3172): manage_site answers it in place of every rule.
	Rules site.RuleChanges `json:"-"`
}

// Publish writes a new release and points the environment at it. An
// environment that requires approval is reached by promote, never by publish.
func (s *Service) Publish(ctx context.Context, actor Actor, req PublishRequest) (*Published, error) {
	st, err := s.Managed(ctx, actor, req.Site)
	if err != nil {
		return nil, err
	}
	env, err := s.publishTarget(st, req)
	if err != nil {
		return nil, err
	}
	base, err := s.basisOf(ctx, st, env)
	if err != nil {
		return nil, err
	}
	built, err := s.prepare(req, base)
	if err != nil {
		return nil, err
	}
	if req.Base != 0 && built.Unchanged(base) {
		rel := *base.Release
		rel.Files = nil
		return &Published{Release: &rel, Env: env.Name, Address: s.Address(ctx, st, env.Name), Unchanged: true, Rules: site.RulesOf(rel.Redirects, rel.Headers, &rel)}, nil
	}
	p := publication{st: st, env: env, req: req, built: built, base: base}
	if p.meta, err = s.releaseMeta(ctx, st); err != nil {
		return nil, err
	}
	if req.DryRun {
		return s.preview(ctx, p)
	}
	rel, err := s.record(ctx, actor, &p)
	if err != nil {
		return nil, err
	}
	s.AfterPublish.Call(ctx, rel, env.Name, actor.Email)
	if s.Invalidate != nil {
		s.Invalidate(st.Name)
	}
	rel.Files, rel.Removed = nil, nil
	return &Published{
		Release: rel, Env: env.Name, Address: s.Address(ctx, st, env.Name), Builds: p.builds, Warnings: p.warnings,
		Rules: site.RulesOf(rel.Redirects, rel.Headers, base.Release),
	}, nil
}

// releaseMeta is import.meta.site (#2784): the number the write then checks.
func (s *Service) releaseMeta(ctx context.Context, st *site.Site) (*sitebuild.SiteMeta, error) {
	releases, err := s.Store.Releases(ctx, st.ID)
	if err != nil {
		return nil, err
	}
	next := 1
	for _, r := range releases {
		next = max(next, r.Number+1)
	}
	return &sitebuild.SiteMeta{Release: next, PublishedAt: time.Now().UTC().Format(time.RFC3339), Site: st.Name}, nil
}

// MayPublish refuses a caller who could not publish to the environment, so
// that a copy fetches nothing on their behalf before being refused.
func (s *Service) MayPublish(ctx context.Context, actor Actor, ref, environment string) error {
	_, _, err := s.PublishTarget(ctx, actor, ref, environment)
	return err
}

// PublishTarget is the site and environment a publish would land in, or why not, so a
// refusal is answered to the request rather than found later.
func (s *Service) PublishTarget(ctx context.Context, actor Actor, ref, environment string) (*site.Site, *site.Environment, error) {
	st, err := s.Find(ctx, ref)
	if err != nil {
		return nil, nil, err
	}
	if err := s.MayEdit(ctx, actor, st); err != nil {
		return nil, nil, err
	}
	env, err := s.publishTarget(st, PublishRequest{Environment: environment})
	if err != nil {
		return nil, nil, err
	}
	return st, env, nil
}

// publishTarget is the environment a publish lands in, or why it cannot.
func (s *Service) publishTarget(st *site.Site, req PublishRequest) (*site.Environment, error) {
	if s.Objects == nil || s.Bucket == "" {
		return nil, refused("this deployment serves no sites: it has no portal bucket, or sites.enabled is false")
	}
	if err := st.Branch.ReadOnly(); err != nil {
		return nil, refusedBy(err)
	}
	name, _ := site.CanonicalEnvironment(cmp.Or(req.Environment, site.EnvDev))
	if name != site.EnvDev {
		return nil, readOnly(name)
	}
	env := st.Environment(name)
	if env == nil {
		return nil, noEnvironment(name)
	}
	if n := utf8.RuneCountInString(req.Note); n > site.MaxNote {
		return nil, refused("The note has %d characters. It can have at most %d.", n, site.MaxNote)
	}
	if req.Base != 0 || req.First {
		if err := checkBase(env, req.Base); err != nil {
			return nil, err
		}
	}
	return env, nil
}

// checkBase refuses to build on anything but what the working environment
// serves now: an edit made against an older release would undo whatever came
// after it.
func checkBase(env *site.Environment, base int) error {
	if base != env.Release {
		return textpatch.StaleBaseError(base, env.Release)
	}
	return nil
}

// readOnly is the refusal of a publish, patch or edit aimed at an environment
// people use: agents and people change dev, and a release reaches every other
// environment by promote.
func readOnly(env string) error {
	return refused("environment %q is read-only: publish, patch and edits change %s, and a release reaches %s by promote", env, site.EnvDev, env)
}

// publication is one publish decided and ready to write.
type publication struct {
	st    *site.Site
	env   *site.Environment
	req   PublishRequest
	built *releasefiles.Built
	base  *releasefiles.Basis
	meta  *sitebuild.SiteMeta
	// builds and warnings are what the render reported, once it has run.
	builds   []sitebuild.Report
	warnings []siterender.Warning
}

// record stores the files and writes the release with the move to it, in the
// one transaction: a move that loses to another leaves no release behind. The
// site's stored files are held from the first file stored until the release
// is recorded, so a release sweep cannot delete one in between
// (sitestore/holds.go).
func (s *Service) record(ctx context.Context, actor Actor, p *publication) (*site.Release, error) {
	hold, err := s.holdUpload(ctx, p.st.ID)
	if err != nil {
		return nil, err
	}
	defer hold.Release(ctx)
	ctx = sitestore.WithHold(ctx, hold)
	trees, err := s.buildTrees(ctx, *p)
	if err != nil {
		return nil, holdRefusal(err)
	}
	rel := &site.Release{
		ID: sitestore.NewReleaseID(), SiteID: p.st.ID, Number: p.meta.Release, Source: p.req.Source, Note: p.req.Note, Base: p.req.Base, Rendered: trees.rendered,
		FileCount: len(trees.output), TotalBytes: site.TotalSize(trees.output), ManifestSHA256: Digest(trees.output), Redirects: p.built.Data.Redirects, Headers: p.built.Data.Headers, Contract: p.built.Data.Contract,
		CreatedBy: actor.Email, RenderIndex: trees.index,
	}
	trees.fill(rel, p.base, p.req.Base != 0)
	if trees.builds != nil {
		rel.PrivateMaps, p.builds, p.warnings = trees.builds.PrivateMaps, trees.builds.Builds, trees.builds.Warnings
	}
	if p.req.Phase != nil {
		p.req.Phase("Switching " + p.env.Name + " to the new release")
	}
	move := &site.Pointer{SiteID: p.st.ID, Environment: p.env.Name, After: p.env.Release, Action: site.ActionPublish, Actor: actor.Email}
	if s.Content != nil && p.st.HasContent(p.env.Name) {
		if move.Render, err = s.prepareContent(ctx, p.st, p.env.Name, ReleaseTrees{
			Redirects: rel.Redirects, Source: trees.source, Output: trees.output, Index: trees.builds, Meta: p.meta,
		}); err != nil {
			return nil, holdRefusal(err)
		}
	}
	if err := s.Store.RecordRelease(ctx, rel, move); err != nil {
		return nil, holdRefusal(err)
	}
	return rel, nil
}

// uploadHolder is a store that holds a site's stored files for a publish; the
// PostgreSQL store is one, and a store that is not holds nothing.
type uploadHolder interface {
	HoldUpload(ctx context.Context, siteID string) (*sitestore.Hold, error)
}

func (s *Service) holdUpload(ctx context.Context, siteID string) (*sitestore.Hold, error) {
	h, ok := s.Store.(uploadHolder)
	if !ok {
		return nil, nil //nolint:nilnil // a nil hold holds nothing
	}
	hold, err := h.HoldUpload(ctx, siteID)
	return hold, holdRefusal(err)
}

// holdRefusal is a publish stopped by its hold on the site's stored files, in
// the hold's words; any other error as it was.
func holdRefusal(err error) error {
	if ended, ok := errors.AsType[*site.BranchEndedError](err); ok {
		return refusedBy(ended)
	}
	for _, held := range []error{sitestore.ErrCleanupRunning, sitestore.ErrHoldExpired} {
		if errors.Is(err, held) {
			return &RefusedError{Err: held, Msg: held.Error()}
		}
	}
	return err
}
