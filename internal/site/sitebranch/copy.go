package sitebranch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitebuild"
	"github.com/txn2/mcp-data-platform/internal/site/siterender"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// copyAtOnce is how many files one copy reads and stores at a time, each held
// whole in memory as a publish holds it.
const copyAtOnce = 8

// storedForms are the forms a file is stored in: itself, and its gzip and
// brotli variants where it has them.
var storedForms = []string{"", "gz", "br"}

// copier copies releases of one site into another. Files are copied as they
// are stored, by digest, never rendered again: a release of the target serves
// the very files the source's does.
type copier struct {
	// ctx carries the target's hold, which recording the release checks.
	ctx    context.Context // one copy, as long as the call
	svc    *sitesvc.Service
	from   *site.Site
	to     *site.Site
	holds  []*sitestore.Hold
	copied sitesvc.ReleaseTrees
	// stored is the objects written to the target.
	mu     sync.Mutex
	stored []string
}

// discard removes the objects written to the target, for a copy into a new
// site that is not kept: no record names them, so deleting the site leaves
// them. One that cannot be removed is logged.
func (c *copier) discard() {
	ctx := context.WithoutCancel(c.ctx)
	for _, key := range c.stored {
		if err := c.svc.Objects.DeleteObject(ctx, c.svc.Bucket, key); err != nil {
			slog.WarnContext(ctx, "sites: removing a file of a copy that failed", "error", logsan.SanitizeForLog(err.Error()))
		}
	}
}

// copying holds the stored files of both sites while one is copied into the
// other, so no release sweep removes a file between its copy and its record.
func (s *Service) copying(ctx context.Context, from, to *site.Site) (*copier, func(), error) {
	source, err := s.Store.HoldUpload(ctx, from.ID)
	if err != nil {
		return nil, nil, err
	}
	target, err := s.Store.HoldUpload(ctx, to.ID)
	if err != nil {
		source.Release(ctx)
		return nil, nil, err
	}
	done := func() {
		source.Release(ctx)
		target.Release(ctx)
	}
	return &copier{
		ctx: sitestore.WithHold(ctx, target), svc: s.Sites, from: from, to: to, holds: []*sitestore.Hold{source, target},
	}, done, nil
}

// release copies the files of one of the source's releases and is a release
// of the target that holds them, with its redirects, headers and application
// contract, not yet recorded.
func (c *copier) release(number int) (*site.Release, error) {
	src, err := c.svc.Store.Release(c.ctx, c.from.ID, number)
	if err != nil {
		return nil, err
	}
	if src.Pruned {
		return nil, refused("release %d of %s was removed by the release limit, so its files are gone", number, c.from.Name)
	}
	if c.copied, err = c.svc.Trees(c.ctx, c.from.ID, c.to.Name, src); err != nil {
		return nil, err
	}
	index, err := c.svc.Store.Tree(c.ctx, src.ID, site.TreeRender)
	if err != nil {
		return nil, err
	}
	if err := c.files(slices.Concat(c.copied.Output, c.copied.Source, index)); err != nil {
		return nil, err
	}
	c.copied.Output, c.copied.Source = byDigest(c.copied.Output), byDigest(c.copied.Source)
	rel := &site.Release{
		ID: sitestore.NewReleaseID(), SiteID: c.to.ID, FileCount: src.FileCount, TotalBytes: src.TotalBytes, ManifestSHA256: src.ManifestSHA256,
		Redirects: src.Redirects, Headers: src.Headers, Contract: src.Contract, Rendered: src.Rendered, PrivateMaps: src.PrivateMaps,
		Files: c.copied.Output,
	}
	if src.Rendered {
		rel.SourceFiles = c.copied.Source
	}
	if len(index) > 0 {
		rel.RenderIndex = &byDigest(index)[0]
	}
	return rel, nil
}

// byDigest is files as the target stores them: every one by its digest,
// whichever way the source kept it.
func byDigest(files []site.File) []site.File {
	out := slices.Clone(files)
	for i := range out {
		out[i].StoredIn = ""
	}
	return out
}

// files copies each stored object the target does not hold yet.
func (c *copier) files(files []site.File) error {
	stored, err := c.svc.Store.StoredFiles(c.ctx, c.to.ID)
	if err != nil {
		return err
	}
	held := make(map[string]bool, len(stored))
	for _, f := range stored {
		if f.StoredIn == "" {
			held[objectOf(f)] = true
		}
	}
	g, ctx := errgroup.WithContext(c.ctx)
	g.SetLimit(copyAtOnce)
	for _, f := range files {
		if held[objectOf(f)] {
			continue
		}
		held[objectOf(f)] = true
		g.Go(func() error { return c.file(ctx, f) })
	}
	return g.Wait() //nolint:wrapcheck // said where it failed
}

// objectOf names a stored object with the variants it has: two files of one
// digest can have been stored with different ones.
func objectOf(f site.File) string {
	return fmt.Sprintf("%s %d %d", f.SHA256, f.GzipSize, f.BrotliSize)
}

func (c *copier) file(ctx context.Context, f site.File) error {
	for _, h := range c.holds {
		if err := h.Renew(ctx); err != nil {
			return err
		}
	}
	for _, form := range storedForms {
		if form == "gz" && f.GzipSize == 0 || form == "br" && f.BrotliSize == 0 {
			continue
		}
		body, _, err := c.svc.Objects.GetObject(ctx, c.svc.Bucket, sitesvc.ObjectKey(c.from.ID, f, form))
		if err != nil {
			return fmt.Errorf("reading %s: %w", f.Path, err)
		}
		to := f
		to.StoredIn = ""
		key := sitesvc.ObjectKey(c.to.ID, to, form)
		if err := c.svc.Objects.PutObject(ctx, c.svc.Bucket, key, body, f.ContentType); err != nil {
			return fmt.Errorf("storing %s: %w", f.Path, err)
		}
		c.mu.Lock()
		c.stored = append(c.stored, key)
		c.mu.Unlock()
	}
	return nil
}

// content renders the copied release with the target's content folders, the
// zero value for a target with none.
func (c *copier) content(rel *site.Release) (site.Rendering, error) {
	if c.svc.Content == nil || !c.to.HasContent(site.EnvDev) {
		return site.Rendering{}, nil
	}
	releases, err := c.svc.Store.Releases(c.ctx, c.to.ID)
	if err != nil {
		return site.Rendering{}, err
	}
	next := 1
	for _, r := range releases {
		next = max(next, r.Number+1)
	}
	// The pages are compiled to read the number the release will have, and
	// recording it refuses any other.
	rel.Number = next
	c.copied.Meta = &sitebuild.SiteMeta{Release: next, PublishedAt: time.Now().UTC().Format(time.RFC3339), Site: c.to.Name}
	out, err := c.svc.Content.Prepare(c.ctx, c.to, site.EnvDev, c.copied)
	if _, ok := errors.AsType[*siterender.RenderError](err); ok {
		return out, refused("the release does not render with the content of %s, so nothing was released: %s", c.to.Name, err.Error())
	}
	return out, err
}
