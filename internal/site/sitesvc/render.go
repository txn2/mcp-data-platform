package sitesvc

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/contentenc"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitebuild"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/internal/site/sitefs"
	"github.com/txn2/mcp-data-platform/internal/site/siterender"
	"github.com/txn2/mcp-data-platform/internal/site/sitetree"
)

const (
	// renderTimeout bounds one render, whatever its budgets allow.
	renderTimeout = 5 * time.Minute
	// renderIndexFile names the record of what each output read.
	renderIndexFile = "index.json.gz"
)

// renderedBasis fills in what a rendered release adds to a basis.
func (s *Service) renderedBasis(ctx context.Context, siteID string, rel *site.Release, output []site.File) (*basis, error) {
	source, err := s.Store.Tree(ctx, rel.ID, site.TreeSource)
	if err != nil {
		return nil, err //nolint:wrapcheck // read by identity
	}
	b := newBasis(rel, source)
	b.output = output
	for _, f := range output {
		b.noteDigest(f)
	}
	if b.index, err = s.readIndex(ctx, siteID, rel); err != nil {
		return nil, err
	}
	return b, nil
}

// readIndex is what a release's outputs read, nil when it has no record of it
// or the record cannot be read: the next render is then a full one.
func (s *Service) readIndex(ctx context.Context, siteID string, rel *site.Release) (*siterender.Index, error) {
	files, err := s.Store.Tree(ctx, rel.ID, site.TreeRender)
	if err != nil {
		return nil, err //nolint:wrapcheck // read by identity
	}
	if len(files) == 0 {
		return nil, nil //nolint:nilnil // no record is a full render
	}
	data, _, err := s.Objects.GetObject(ctx, s.Bucket, ObjectKey(siteID, files[0], ""))
	if err != nil {
		return nil, nil //nolint:nilnil,nilerr // a lost record costs a full render, never the publish
	}
	return siterender.DecodeIndex(data), nil
}

// Warnings are what a release's render warned of (#2960), [] for none.
func (s *Service) Warnings(ctx context.Context, rel *site.Release) ([]siterender.Warning, error) {
	if !rel.Rendered || rel.Pruned {
		return []siterender.Warning{}, nil
	}
	index, err := s.readIndex(ctx, rel.SiteID, rel)
	if err != nil || index == nil || index.Warnings == nil {
		return []siterender.Warning{}, err
	}
	return index.Warnings, nil
}

// builtTrees are the trees of a release about to be written.
type builtTrees struct {
	rendered bool
	// source and stored are the whole source tree and the part that is new.
	source, stored []site.File
	removed        []string
	output         []site.File
	index          *site.File
	builds         *siterender.Index
}

// fill writes the trees onto a release: only what differs from the parent when
// the release can amend it, and the whole of each tree otherwise.
func (t *builtTrees) fill(rel *site.Release, base *basis, derived bool) {
	rel.Files = t.output
	if t.rendered {
		rel.SourceFiles = t.source
	}
	if !derived || base.release == nil || base.release.ManifestDepth+1 >= maxManifestDepth || base.release.Rendered != t.rendered {
		return
	}
	rel.ManifestParent, rel.ManifestDepth = base.release.ID, base.release.ManifestDepth+1
	rel.Files, rel.Removed = sitetree.Delta(base.output, t.output)
	if t.rendered {
		rel.SourceFiles, rel.SourceRemoved = t.stored, t.removed
	}
}

// buildTrees stores a publish's source and, for a site with layouts, renders it.
func (s *Service) buildTrees(ctx context.Context, p publication) (*builtTrees, error) {
	stored, err := s.store(ctx, p.st.ID, p.built, p.base, p.req)
	if err != nil {
		return nil, err
	}
	whole := append(slices.Clone(p.built.kept), stored...)
	trees := &builtTrees{source: whole, stored: stored, removed: p.built.removed, output: whole}
	fsys := s.treeFS(ctx, p.st.ID, whole, p.built.inputs)
	if !siterender.Active(fsys) {
		return trees, nil
	}
	sink := s.newOutputSink(ctx, p, whole, false)
	index, err := s.render(ctx, renderJob{fsys, whole}, p, sink)
	if err != nil {
		return nil, err
	}
	trees.rendered, trees.output, trees.builds = true, sink.output(), index
	if trees.index, err = s.storeIndex(ctx, p.st.ID, index); err != nil {
		return nil, err
	}
	return trees, nil
}

// preview answers a dry run: the same render, storing nothing, with the
// target's content records on a site with content folders (#3094).
func (s *Service) preview(ctx context.Context, p publication) (*Published, error) {
	whole := previewSource(p.built)
	out := &Published{
		Env: p.env.Name, Address: s.Address(ctx, p.st, p.env.Name),
		Rules: site.RulesOf(p.built.data.Redirects, p.built.data.Headers, p.base.release),
	}
	if p.base.release != nil { // none before an environment's first publish (#2817)
		out.Release = p.base.release.WithoutFiles()
	}
	t := ReleaseTrees{Redirects: p.built.data.Redirects, Source: whole, Output: whole, Meta: p.meta, Unstored: p.built.inputs}
	if fsys := s.treeFS(ctx, p.st.ID, whole, p.built.inputs); siterender.Active(fsys) {
		sink := s.newOutputSink(ctx, p, whole, true)
		index, err := s.render(ctx, renderJob{fsys, whole}, p, sink)
		if err != nil {
			return nil, err
		}
		t.Output, t.Index, out.Builds, out.Warnings = sink.output(), index, index.Builds, index.Warnings
	}
	var made *sitetree.ContentPreview
	if s.Content != nil && p.st.HasContent(p.env.Name) {
		var err error
		if made, err = s.Content.Preview(ctx, p.st, p.env.Name, t); err != nil {
			return nil, err //nolint:wrapcheck // the renderer's refusal
		}
	}
	out.OutputsChanged, out.Outputs = sitetree.DryRun(p.env.Name, p.base.output, t.Output, made)
	return out, nil
}

// ReleaseBuild is a release as its build tools read it (#2783-#2785); Index is
// nil for a release not rendered, or whose record is lost.
type ReleaseBuild struct {
	Release        *site.Release
	Source, Output fs.FS
	Index          *siterender.Index
}

// ReadBuild reads release number, or 0 for environment's, for an editor.
func (s *Service) ReadBuild(ctx context.Context, actor Actor, ref, environment string, number int) (*ReleaseBuild, error) {
	st, err := s.Find(ctx, ref)
	if err != nil {
		return nil, err
	}
	if err := s.MayEdit(ctx, actor, st); err != nil {
		return nil, err
	}
	if number == 0 {
		tree, err := s.treeOf(ctx, st, cmp.Or(environment, site.EnvDev), site.TreeSource)
		if err != nil {
			return nil, err
		}
		number = tree.rel.Number
	}
	rel, err := s.Store.Release(ctx, st.ID, number)
	if err != nil {
		return nil, err //nolint:wrapcheck // read by identity
	}
	source, err := s.treeFiles(ctx, rel, site.TreeSource)
	if err != nil {
		return nil, err
	}
	output, err := s.Store.Files(ctx, rel.ID)
	if err != nil {
		return nil, err //nolint:wrapcheck // read by identity
	}
	index, err := s.readIndex(ctx, st.ID, rel)
	if err != nil {
		return nil, err
	}
	return &ReleaseBuild{Release: rel, Source: s.treeFS(ctx, st.ID, source, nil), Output: s.treeFS(ctx, st.ID, output, nil), Index: index}, nil
}

// previewSource is the source tree a dry run renders, its new files not stored.
func previewSource(b *built) []site.File {
	whole := slices.Clone(b.kept)
	for _, in := range b.inputs {
		whole = append(whole, site.File{Path: in.Path, SHA256: in.sum, ContentType: contentTypeOf(in.Path), Size: int64(len(in.Body))})
	}
	return whole
}

// renderJob is one render's input.
type renderJob struct {
	fsys  fs.FS
	whole []site.File
}

func (s *Service) render(ctx context.Context, job renderJob, p publication, sink *outputSink) (*siterender.Index, error) {
	opts := siterender.Options{Previous: p.base.index, Changed: sitetree.ChangedPaths(p.base.files, job.whole), Site: p.meta}
	if s.Content != nil && p.st.HasContent(p.env.Name) {
		// A collection the release does not hold is in a content folder, and a
		// publish reads none of its records (#3024).
		opts.Content = &siterender.Content{Unread: s.unreadCollections(ctx, p.st, p.env.Name)}
	}
	index, err := s.RenderTree(ctx, job.fsys, opts, sink, p.req.Phase)
	if werr := sink.wait(); err == nil {
		err = werr
	}
	if err != nil {
		return nil, err //nolint:wrapcheck // the renderer's own sentence, naming the files
	}
	return index, nil
}

// RenderTree renders a tree within the deployment's limits, one at a time on a
// replica, telling phase when it starts.
func (s *Service) RenderTree(ctx context.Context, fsys fs.FS, opts siterender.Options, sink siterender.Sink, phase func(string)) (*siterender.Index, error) {
	s.rendering.Lock()
	defer s.rendering.Unlock()
	if phase != nil {
		phase("Rendering")
	}
	ctx, cancel := context.WithTimeout(ctx, renderTimeout)
	defer cancel()
	limits := s.cfg().Limits()
	opts.Limits = siterender.Limits{PageBytes: limits.MaxFileBytes, TotalBytes: limits.MaxReleaseBytes, Pages: limits.MaxFiles}
	opts.Fetch, opts.Stylesheets = s.Fetch, s.Stylesheets
	return siterender.Render(ctx, fsys, opts, sink) //nolint:wrapcheck // the renderer's own sentence, naming the files
}

// ContentRenderer renders a release with an environment's content (#2955).
type ContentRenderer interface {
	// Prepare renders the release for an environment about to serve it, and
	// refuses one that does not render with the environment's records.
	Prepare(ctx context.Context, st *site.Site, env string, t ReleaseTrees) (site.Rendering, error)
	// Preview is Prepare storing nothing, for a dry run (#3094).
	Preview(ctx context.Context, st *site.Site, env string, t ReleaseTrees) (*sitetree.ContentPreview, error)
	// Forget removes what it stored for a deleted site.
	Forget(ctx context.Context, siteID string)
	// Collections names the content collections an environment's folders
	// hold, without reading a record.
	Collections(ctx context.Context, st *site.Site, env string) ([]string, error)
}

// unreadCollections names the content collections a publish to env checks the
// release without, so a page that fails on an empty one can say which. The
// names only make the message clearer: a folder that cannot be listed leaves
// the publish as it was, with the renderer's own message.
func (s *Service) unreadCollections(ctx context.Context, st *site.Site, env string) []string {
	names, err := s.Content.Collections(ctx, st, env)
	if err != nil {
		return nil
	}
	return names
}

// ReleaseTrees are a release's files as a content render takes them: what it
// is rendered from, what it serves on its own, and what each output read.
type ReleaseTrees struct {
	Redirects      []site.Redirect
	Source, Output []site.File
	Index          *siterender.Index
	// Meta is what the release was compiled with.
	Meta     *sitebuild.SiteMeta
	Unstored []InputFile // a dry run's new files, read from memory (#3094)
}

// Trees reads a release's.
func (s *Service) Trees(ctx context.Context, siteID, name string, rel *site.Release) (ReleaseTrees, error) {
	output, err := s.Store.Files(ctx, rel.ID)
	if err != nil {
		return ReleaseTrees{}, err //nolint:wrapcheck // read by identity
	}
	t := ReleaseTrees{Redirects: rel.Redirects, Source: output, Output: output, Meta: &sitebuild.SiteMeta{
		Release: rel.Number, PublishedAt: rel.CreatedAt.UTC().Format(time.RFC3339), Site: name,
	}}
	if !rel.Rendered {
		return t, nil
	}
	if t.Source, err = s.Store.Tree(ctx, rel.ID, site.TreeSource); err != nil {
		return t, err //nolint:wrapcheck // read by identity
	}
	t.Index, err = s.readIndex(ctx, siteID, rel)
	return t, err
}

// moveContent renders the release an environment is about to move to with the
// environment's content.
func (s *Service) moveContent(ctx context.Context, m repoint) (site.Rendering, error) {
	if s.Content == nil || !m.st.HasContent(m.env.Name) {
		return site.Rendering{}, nil
	}
	rel, err := s.Store.Release(ctx, m.st.ID, m.to)
	if err != nil {
		return site.Rendering{}, err //nolint:wrapcheck // read by identity
	}
	t, err := s.Trees(ctx, m.st.ID, m.st.Name, rel)
	if err != nil {
		return site.Rendering{}, err
	}
	return s.prepareContent(ctx, m.st, m.env.Name, t)
}

func (s *Service) prepareContent(ctx context.Context, st *site.Site, env string, t ReleaseTrees) (site.Rendering, error) {
	out, err := s.Content.Prepare(ctx, st, env, t)
	if _, ok := errors.AsType[*siterender.RenderError](err); ok {
		return out, refused("the release does not render with the content of %s, so %s is unchanged: %s", env, env, err.Error())
	}
	return out, err //nolint:wrapcheck // the renderer's own sentence
}

// PutFile stores a file a content render wrote, under the render's own prefix.
func (s *Service) PutFile(ctx context.Context, siteID, storedIn, name string, body []byte) (*site.File, error) {
	clean, err := CleanPath(name)
	if err != nil {
		return nil, refusedBy(err)
	}
	sum := sha256.Sum256(body)
	return s.storeFile(ctx, siteID, InputFile{Path: clean, Body: body, sum: hex.EncodeToString(sum[:]), storedIn: storedIn}, &basis{})
}

// ReadStored reads one of a site's stored files.
func (s *Service) ReadStored(ctx context.Context, siteID string, f site.File) ([]byte, error) {
	body, _, err := s.Objects.GetObject(ctx, s.Bucket, ObjectKey(siteID, f, ""))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", f.Path, err)
	}
	return body, nil
}

// Limits are what a site may hold.
func (s *Service) Limits() siteconfig.Config { return s.cfg().Limits() }

func (s *Service) storeIndex(ctx context.Context, siteID string, index *siterender.Index) (*site.File, error) {
	raw, err := json.Marshal(index)
	if err != nil {
		return nil, fmt.Errorf("encoding the render index: %w", err)
	}
	body, err := contentenc.Gzip(raw)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(body)
	f := &site.File{Path: renderIndexFile, SHA256: hex.EncodeToString(sum[:]), ContentType: "application/gzip", Size: int64(len(body))}
	if err := s.Objects.PutObject(ctx, s.Bucket, ObjectKey(siteID, *f, ""), body, f.ContentType); err != nil {
		return nil, fmt.Errorf("storing the render index: %w", err)
	}
	return f, nil
}

// outputSink stores a render's output as it is produced, a few files at a time,
// so that what is held is bounded by those few and not by the size of the site.
type outputSink struct {
	s      *Service
	ctx    context.Context
	siteID string
	base   *basis
	source map[string]site.File
	before map[string]site.File
	limits siteconfig.Config
	dryRun bool
	g      *errgroup.Group
	mu     sync.Mutex
	files  []site.File
	total  int64
}

func (s *Service) newOutputSink(ctx context.Context, p publication, whole []site.File, dryRun bool) *outputSink {
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(parallelUploads)
	return &outputSink{
		s: s, ctx: gctx, siteID: p.st.ID, base: p.base, source: pathIndex(whole), before: pathIndex(p.base.output),
		limits: s.cfg().Limits(), dryRun: dryRun, g: g,
	}
}

func (o *outputSink) add(f site.File) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.files = append(o.files, f)
	o.total += f.Size
	switch {
	case len(o.files) > o.limits.MaxFiles:
		return refused("the render produced more than the %d files sites.max_release_files allows", o.limits.MaxFiles)
	case o.total > o.limits.MaxReleaseBytes:
		return refused("the render produced more than the %d bytes sites.max_release_bytes allows", o.limits.MaxReleaseBytes)
	}
	return nil
}

// Put stores one rendered file, or only measures it on a dry run.
func (o *outputSink) Put(name string, body []byte) error {
	clean, err := CleanPath(name)
	if err != nil {
		return refusedBy(err)
	}
	sum := sha256.Sum256(body)
	in := InputFile{Path: clean, Body: body, sum: hex.EncodeToString(sum[:])}
	if o.dryRun {
		return o.add(site.File{Path: clean, SHA256: in.sum, ContentType: contentTypeOf(clean), Size: int64(len(body))})
	}
	o.g.Go(func() error {
		f, err := o.s.storeFile(o.ctx, o.siteID, in, &basis{byDigest: o.base.byDigest})
		if err != nil {
			return fmt.Errorf("storing %s: %w", clean, err)
		}
		return o.add(*f)
	})
	return nil
}

// Copy serves a source file as it is, under the object it already has.
func (o *outputSink) Copy(name string) error {
	f, ok := o.source[name]
	if !ok {
		return refused("the render copied %q, which is not in the source", name)
	}
	return o.add(f)
}

// Keep carries an output of the release this one is based on.
func (o *outputSink) Keep(name string) error {
	f, ok := o.before[name]
	if !ok {
		return refused("the render kept %q, which the base release does not serve", name)
	}
	return o.add(f)
}

func (o *outputSink) wait() error {
	if err := o.g.Wait(); err != nil {
		return err //nolint:wrapcheck // each file's own sentence
	}
	return nil
}

func (o *outputSink) output() []site.File {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.files)
}

// treeFS is a release's source as a file system, its new files read from memory
// and the rest from the objects they are stored under when they are opened.
func (s *Service) treeFS(ctx context.Context, siteID string, files []site.File, pending []InputFile) fs.FS {
	bodies := make(map[string][]byte, len(pending))
	for _, in := range pending {
		bodies[in.Path] = in.Body
	}
	entries := make([]sitefs.Entry, 0, len(files))
	byPath := pathIndex(files)
	for _, f := range files {
		entries = append(entries, sitefs.Entry{Path: f.Path, Size: f.Size})
	}
	return sitefs.New(entries, func(name string) ([]byte, error) {
		if body, ok := bodies[name]; ok {
			return slices.Clone(body), nil
		}
		body, _, err := s.Objects.GetObject(ctx, s.Bucket, ObjectKey(siteID, byPath[name], ""))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", name, err)
		}
		return body, nil
	})
}
