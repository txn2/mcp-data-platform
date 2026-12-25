// Package sitecontent makes a site's pages from content (#2955). A release is
// the site's code; an environment's pages are that release rendered with the
// records in the environment's content folders. One replica renders a change
// in the background and every replica serves the result as static files.
package sitecontent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitepath"
	"github.com/txn2/mcp-data-platform/internal/site/siterender"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetree"
)

const (
	// maxContentBytes bounds the records one environment renders with, which
	// are held in memory while it does.
	maxContentBytes = 64 << 20
	maxRecordBytes  = 4 << 20
	parallelReads   = 16
	// maxRenders bounds the renders spent finding which records of one change
	// are bad.
	maxRenders = 24
)

// Store keeps renders; *sitestore.Store is one.
type Store interface {
	ServedMedia(ctx context.Context, siteID, env string) ([]site.Mount, error)
	ContentFiles(ctx context.Context, m site.Mount) ([]sitestore.ContentFile, error)
	ContentEnvironments(ctx context.Context) ([]sitestore.ContentEnvironment, error)
	SaveRender(ctx context.Context, r sitestore.Render) error
	RenderState(ctx context.Context, id string, state any) ([]site.File, bool, error)
	SetRender(ctx context.Context, e sitestore.ContentEnvironment, r site.Rendering) (bool, error)
	SetContentNext(ctx context.Context, e sitestore.ContentEnvironment, next *time.Time) error
	ExpireRenders(ctx context.Context) ([]string, error)
	RenderedFiles(ctx context.Context, siteID string) ([]site.File, error)
	Release(ctx context.Context, siteID string, number int) (*site.Release, error)
}

// Service is what a render takes from the sites service.
type Service interface {
	Trees(ctx context.Context, siteID, name string, rel *site.Release) (sitesvc.ReleaseTrees, error)
	RenderTree(ctx context.Context, fsys fs.FS, opts siterender.Options, sink siterender.Sink, phase func(string)) (*siterender.Index, error)
	PutFile(ctx context.Context, siteID, storedIn, name string, body []byte) (*site.File, error)
	ReadStored(ctx context.Context, siteID string, f site.File) ([]byte, error)
}

// Renderer renders environments with their content.
type Renderer struct {
	Store   Store
	Service Service
	// Read reads a managed resource by its storage key.
	Read func(ctx context.Context, key string) ([]byte, error)
	// Invalidate forgets what this replica holds of a site, nil for nothing.
	Invalidate func(site string)
	Objects    Objects
	Bucket     string
	MaxFiles   func() int
}

// record is a content file as it was last read.
type record struct {
	Stamp string `json:"stamp"`
	Body  []byte `json:"body"`
	// Until is when it stops being shown (#3253), nil for never.
	Until *time.Time `json:"until,omitempty"`
}

// state is what a render was made from, kept for the next.
type state struct {
	// Release is the manifest of the release rendered, and Mounts the folders
	// served beside it: a change to either starts again from the release.
	Release string             `json:"release"`
	Mounts  string             `json:"mounts"`
	Index   *siterender.Index  `json:"index"`
	Records map[string]record  `json:"records"`
	Failed  map[string]failure `json:"failed"`
}

// failure is a record that does not render, and the version of it that did not.
type failure struct {
	Stamp string `json:"stamp"`
	site.ContentFailure
}

// folder is what an environment's content folders hold.
type folder struct {
	files  map[string]sitestore.ContentFile // by the path of the tree it stands at
	mounts []site.Mount
	// content is whether any folder is content.
	content bool
	stamp   string
	// hidden are the paths a file stands at that is not shown now (#3253),
	// next when what is shown next changes by the clock, and due that time on
	// this replica's clock. at is the database's when the files were read.
	hidden map[string]bool
	next   *time.Time
	due    time.Time
	at     time.Time
	// conflict is why what they hold cannot be rendered at all.
	conflict error
}

// current is what an environment serves now.
type current struct {
	id    string
	files []site.File
	state
}

func (c *current) byPath() map[string]site.File {
	out := make(map[string]site.File, len(c.files))
	for _, f := range c.files {
		out[f.Path] = f
	}
	return out
}

// list reads what an environment's content folders hold.
func (r *Renderer) list(ctx context.Context, siteID, env string) (*folder, error) {
	mounts, err := r.Store.ServedMedia(ctx, siteID, env)
	if err != nil {
		return nil, err
	}
	out := &folder{files: map[string]sitestore.ContentFile{}, hidden: map[string]bool{}, mounts: mounts}
	sum := sha256.New()
	_, _ = fmt.Fprintln(sum, mountsKey(mounts))
	for _, m := range mounts {
		if !m.Content {
			continue
		}
		out.content = true
		files, err := r.Store.ContentFiles(ctx, m)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			at := path.Join(siterender.RecordDir(f.Collection), f.Name)
			if clean, err := sitepath.CleanPath(at); err != nil || clean != at || !siterender.IsContentRecord(f.Collection+"/"+f.Name) {
				continue
			}
			out.at = f.At
			out.read(at, f)
			if f.Hidden {
				continue
			}
			if _, taken := out.files[at]; taken {
				out.conflict = &siterender.RenderError{Failures: []siterender.Failure{{
					File: at, Record: at, Message: "two content folders of the site hold this file",
				}}}
			}
			out.files[at] = f
			_, _ = fmt.Fprintln(sum, at, f.Stamp)
		}
	}
	out.stamp = hex.EncodeToString(sum.Sum(nil))
	return out, nil
}

func mountsKey(mounts []site.Mount) string {
	var b strings.Builder
	for _, m := range mounts {
		fmt.Fprintf(&b, "%s %t %s;", m.Prefix, m.Content, m.Library())
	}
	return b.String()
}

// read reads the records at paths. One too large to be a record is a failure.
func (r *Renderer) read(ctx context.Context, f *folder, paths []string) (recs map[string]record, tooLarge map[string]failure, err error) {
	bodies := make([][]byte, len(paths))
	failed := map[string]failure{}
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(parallelReads)
	for i, p := range paths {
		file := f.files[p]
		if file.Size > maxRecordBytes {
			failed[p] = failure{file.Stamp, site.ContentFailure{Record: recordName(p), Message: fmt.Sprintf("the file is %d bytes; a record holds at most %d", file.Size, maxRecordBytes)}}
			continue
		}
		g.Go(func() (err error) {
			bodies[i], err = r.Read(gctx, file.Key)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, nil, fmt.Errorf("reading content: %w", err)
	}
	out := make(map[string]record, len(paths))
	for i, p := range paths {
		if _, bad := failed[p]; !bad {
			out[p] = record{Stamp: f.files[p].Stamp, Body: bodies[i], Until: f.files[p].Until}
		}
	}
	return out, failed, nil
}

// recordName is a record as its folder names it.
func recordName(treePath string) string {
	return strings.TrimPrefix(treePath, siterender.RecordDir("")+"/")
}

// changedRecords are the files whose current version neither rendered nor
// failed before.
func changedRecords(f *folder, s state) []string {
	var out []string
	for p, file := range f.files {
		if s.Records[p].Stamp != file.Stamp && s.Failed[p].Stamp != file.Stamp {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

// remaining are the records that rendered before and are still there, and the
// failures that still stand.
func remaining(f *folder, s state) (good map[string]record, failed map[string]failure) {
	good, failed = map[string]record{}, map[string]failure{}
	for p, rec := range s.Records {
		if _, ok := f.files[p]; ok {
			good[p] = rec
		}
	}
	for p, bad := range s.Failed {
		if file, there := f.files[p]; there && file.Stamp == bad.Stamp {
			failed[p] = bad
		}
	}
	return good, failed
}

func checkSize(recs map[string]record) error {
	total := 0
	for _, r := range recs {
		total += len(r.Body)
	}
	if total > maxContentBytes {
		return &siterender.RenderError{Failures: []siterender.Failure{{
			Message: fmt.Sprintf("the content folders hold %d bytes of records; a site renders with at most %d", total, maxContentBytes),
		}}}
	}
	return nil
}

// Prepare renders a release for an environment about to serve it. A record
// already known not to render stays at its last good version; any other that
// fails refuses the move.
func (r *Renderer) Prepare(ctx context.Context, st *site.Site, env string, t sitesvc.ReleaseTrees) (site.Rendering, error) {
	m, err := r.renderMove(ctx, st.ID, env, t, false)
	if err != nil || m == nil {
		return site.Rendering{}, err
	}
	again := m.job.release != m.cur.Release
	out, err := r.save(ctx, m.job, m.res, m.good, retried(m.failed, again))
	if len(m.failed) > 0 && again {
		out.Stamp = "" // so the loop tries them
	}
	return out, err
}

// Preview renders a release for an environment as Prepare does and stores
// nothing: what a publish's dry run reports (#3094). It is nil for an
// environment whose folders hold no content, or a release with nothing to
// render.
func (r *Renderer) Preview(ctx context.Context, st *site.Site, env string, t sitesvc.ReleaseTrees) (*sitetree.ContentPreview, error) {
	m, err := r.renderMove(ctx, st.ID, env, t, true)
	if bad, ok := errors.AsType[*siterender.RenderError](err); ok {
		return nil, &sitesvc.RefusedError{Err: bad, Msg: fmt.Sprintf("the release does not render with the content of %s: %s", env, bad.Error())}
	}
	if err != nil || m == nil {
		return nil, err
	}
	collections := collectionsOf(m.good)
	out := &sitetree.ContentPreview{Files: m.res.files}
	out.Pages, out.Templates = contentOutputs(m.res.index, collections)
	if m.cur.id != "" {
		had := collectionsOf(m.cur.Records)
		out.Served = m.cur.files
		out.WasContent, _ = contentOutputs(m.cur.Index, had)
		maps.Copy(collections, had)
	}
	out.Collections = slices.Sorted(maps.Keys(collections))
	return out, nil
}

// moving is a release rendered for an environment about to serve it.
type moving struct {
	job    *job
	cur    *current
	res    *result
	good   map[string]record
	failed map[string]failure
}

// renderMove renders a release with an environment's records, storing
// nothing when dry; nil when the environment's folders hold no content or the
// release has nothing to render.
func (r *Renderer) renderMove(ctx context.Context, siteID, env string, t sitesvc.ReleaseTrees, dry bool) (*moving, error) {
	f, err := r.list(ctx, siteID, env)
	if err != nil || !f.content {
		return nil, err
	}
	if f.conflict != nil {
		return nil, named(f.conflict)
	}
	cur, err := r.served(ctx, siteID, env)
	if err != nil {
		return nil, err
	}
	good, failed, err := r.toMove(ctx, f, cur.state)
	if err != nil {
		return nil, err
	}
	job := newJob(r, siteID, t, cur, f)
	job.dry = dry
	if !job.active() {
		return nil, nil //nolint:nilnil // nothing to render
	}
	res, err := job.move(ctx, good)
	if err != nil {
		return nil, err
	}
	return &moving{job: job, cur: cur, res: res, good: good, failed: failed}, nil
}

// Collections names the content collections an environment's folders hold,
// from their listing alone (#3024): a publish checks a release without them.
func (r *Renderer) Collections(ctx context.Context, st *site.Site, env string) ([]string, error) {
	f, err := r.list(ctx, st.ID, env)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for p := range f.files {
		names[path.Base(path.Dir(p))] = true
	}
	return slices.Sorted(maps.Keys(names)), nil
}

// Behind reports whether an environment's folders changed since its pages were
// made (#3390).
func (r *Renderer) Behind(ctx context.Context, siteID, env string) (bool, error) {
	f, err := r.list(ctx, siteID, env)
	if err != nil || !f.content {
		return false, err
	}
	envs, err := r.Store.ContentEnvironments(ctx)
	if err != nil {
		return false, err
	}
	i := slices.IndexFunc(envs, func(e sitestore.ContentEnvironment) bool { return e.SiteID == siteID && e.Name == env })
	return i >= 0 && envs[i].Stamp != f.stamp, nil
}

// toMove are the records a move renders with, and the failures that stand.
func (r *Renderer) toMove(ctx context.Context, f *folder, s state) (good map[string]record, failed map[string]failure, err error) {
	good, failed = remaining(f, s)
	fresh, tooLarge, err := r.read(ctx, f, changedRecords(f, s))
	if err != nil {
		return nil, nil, err
	}
	for _, bad := range tooLarge {
		return nil, nil, &siterender.RenderError{Failures: []siterender.Failure{{File: bad.Record, Message: bad.Message}}}
	}
	maps.Copy(good, fresh)
	return good, failed, nil
}

// retried is failures that stand, or with again, that are tried at the next
// render: another release may render the records that failed.
func retried(failed map[string]failure, again bool) map[string]failure {
	if !again {
		return failed
	}
	out := make(map[string]failure, len(failed))
	for p, bad := range failed {
		bad.Stamp = ""
		out[p] = bad
	}
	return out
}

// named is a render error that says which record is at fault.
func named(err error) error {
	if bad, ok := errors.AsType[*siterender.RenderError](err); ok {
		for i, f := range bad.Failures {
			if f.Record != "" && f.Record != f.File {
				bad.Failures[i].Message = recordName(f.Record) + ": " + f.Message
			}
		}
	}
	return err
}

// served is what an environment serves from content now, the zero value for
// nothing.
func (r *Renderer) served(ctx context.Context, siteID, env string) (*current, error) {
	envs, err := r.Store.ContentEnvironments(ctx)
	if err != nil {
		return nil, err
	}
	for _, e := range envs {
		if e.SiteID == siteID && e.Name == env {
			return r.load(ctx, e.RenderID)
		}
	}
	return &current{}, nil
}

func (r *Renderer) load(ctx context.Context, renderID string) (*current, error) {
	out := &current{}
	if renderID == "" {
		return out, nil
	}
	files, ok, err := r.Store.RenderState(ctx, renderID, &out.state)
	if err != nil {
		return nil, err
	}
	if !ok {
		return &current{}, nil
	}
	out.id, out.files = renderID, files
	return out, nil
}

func (r *Renderer) save(ctx context.Context, j *job, res *result, good map[string]record, failed map[string]failure) (site.Rendering, error) {
	err := r.Store.SaveRender(ctx, sitestore.Render{
		ID: res.id, SiteID: j.siteID, Records: len(good), Pages: res.pages, Files: res.files,
		State: state{Release: j.release, Mounts: mountsKey(j.folder.mounts), Index: res.index, Records: good, Failed: failed},
	})
	if err != nil {
		return site.Rendering{}, err
	}
	return site.Rendering{ID: res.id, Stamp: j.folder.stamp, Failures: failuresOf(failed), Next: j.folder.next}, nil
}

func failuresOf(failed map[string]failure) []site.ContentFailure {
	out := make([]site.ContentFailure, 0, len(failed))
	for _, p := range slices.Sorted(maps.Keys(failed)) {
		out = append(out, failed[p].ContentFailure)
	}
	return out
}

// reconcile brings one environment up to date with its content, and is when
// its records next change by the clock, zero for never.
func (r *Renderer) reconcile(ctx context.Context, e sitestore.ContentEnvironment) (time.Time, error) {
	f, err := r.list(ctx, e.SiteID, e.Name)
	if err != nil {
		return time.Time{}, err
	}
	switch {
	case !f.content:
		return time.Time{}, r.serve(ctx, e, site.Rendering{})
	case f.stamp == e.Stamp && sameTime(f.next, e.Next):
		return f.due, nil
	case f.stamp == e.Stamp:
		return f.due, r.Store.SetContentNext(ctx, e, f.next)
	}
	out, err := r.rendered(ctx, e, f)
	if err != nil {
		return f.due, r.failed(ctx, e, f, err)
	}
	return f.due, r.serve(ctx, e, out)
}

// rendered is the environment rendered with what its content folders hold, a
// record that does not render left at its last good version.
func (r *Renderer) rendered(ctx context.Context, e sitestore.ContentEnvironment, f *folder) (site.Rendering, error) {
	started := time.Now()
	if f.conflict != nil {
		return site.Rendering{}, f.conflict
	}
	cur, err := r.load(ctx, e.RenderID)
	if err != nil {
		return site.Rendering{}, err
	}
	rel, err := r.Store.Release(ctx, e.SiteID, e.Release)
	if err != nil {
		return site.Rendering{}, err
	}
	trees, err := r.Service.Trees(ctx, e.SiteID, e.Site, rel)
	if err != nil {
		return site.Rendering{}, err
	}
	job := newJob(r, e.SiteID, trees, cur, f)
	if !job.active() {
		return site.Rendering{}, &siterender.RenderError{Failures: []siterender.Failure{{Message: "the release has no templates to make pages with"}}}
	}
	good, failed := remaining(f, cur.state)
	changed := changedRecords(f, cur.state)
	fresh, tooLarge, err := r.read(ctx, f, changed)
	if err != nil {
		return site.Rendering{}, err
	}
	maps.Copy(failed, tooLarge)
	all := maps.Clone(good)
	maps.Copy(all, fresh)
	if err := job.check(all); err != nil {
		return site.Rendering{}, err
	}
	good, res, err := job.settle(ctx, good, fresh, failed)
	if err != nil {
		return site.Rendering{}, err
	}
	out, err := r.save(ctx, job, res, good, failed)
	_, out.Hid = f.ended(cur.state)
	slog.InfoContext(ctx, "sites: rendered pages from content", "site", e.Site, "environment", e.Name, "changed", len(changed),
		"records", len(good), "written", res.written, "failed", len(failed), "duration", time.Since(started))
	return out, err
}

func asFailures(bad *siterender.RenderError) []site.ContentFailure {
	out := make([]site.ContentFailure, 0, len(bad.Failures))
	for _, f := range bad.Failures {
		out = append(out, contentFailure(f))
	}
	return out
}

func contentFailure(f siterender.Failure) site.ContentFailure {
	out := site.ContentFailure{Record: recordName(f.Record), File: f.File, Line: f.Line, Message: f.Message}
	if f.File == f.Record {
		out.File = ""
	}
	return out
}

func (r *Renderer) serve(ctx context.Context, e sitestore.ContentEnvironment, out site.Rendering) error {
	moved, err := r.Store.SetRender(ctx, e, out)
	if err != nil {
		return err
	}
	if !moved {
		slog.DebugContext(ctx, "sites: an environment moved while its content was rendered", "site", logsan.SanitizeForLog(e.Site), "environment", e.Name)
		return nil
	}
	if r.Invalidate != nil {
		r.Invalidate(e.Site)
	}
	return nil
}
