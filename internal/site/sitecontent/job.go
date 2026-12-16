package sitecontent

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitefs"
	"github.com/txn2/mcp-data-platform/internal/site/sitepath"
	"github.com/txn2/mcp-data-platform/internal/site/siterender"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

const parallelWrites = 8

// job is one environment's render: a release, and what the environment serves
// now.
type job struct {
	r       *Renderer
	siteID  string
	release string
	trees   sitesvc.ReleaseTrees
	cur     *current
	folder  *folder
	renders int
	// dry renders and stores nothing (#3094).
	dry bool
}

func newJob(r *Renderer, siteID string, t sitesvc.ReleaseTrees, cur *current, f *folder) *job {
	return &job{r: r, siteID: siteID, release: sitepath.Digest(t.Source), trees: t, cur: cur, folder: f}
}

// active reports a release with something to render.
func (j *job) active() bool { return siterender.Active(j.tree(context.Background(), nil)) }

// result is a render that succeeded.
type result struct {
	id             string
	files          []site.File
	pages, written int
	index          *siterender.Index
}

// base is what a render starts from: what the environment serves, or the
// release's own output when that is of another release.
func (j *job) base() (files []site.File, index *siterender.Index, records map[string]record) {
	if j.cur.id != "" && j.cur.Release == j.release && j.cur.Mounts == mountsKey(j.folder.mounts) {
		return j.cur.files, j.cur.Index, j.cur.Records
	}
	return j.trees.Output, j.trees.Index, nil
}

// render renders the release with recs.
func (j *job) render(ctx context.Context, recs map[string]record) (*result, error) {
	j.renders++
	base, index, had := j.base()
	out := &result{id: newID()}
	w := newWriter(ctx, j, out.id, base)
	collections := collectionsOf(recs)
	opts := siterender.Options{
		Compiled: index, Site: j.trees.Meta, Content: &siterender.Content{Collections: collections, Taken: j.taken},
	}
	if maps.Equal(collections, collectionsOf(had)) {
		// A page does not record that it read a collection that was not there,
		// so a new one renders them all.
		opts.Previous, opts.Changed = index, changedBetween(had, recs)
	}
	var err error
	out.index, err = j.r.Service.RenderTree(ctx, j.tree(ctx, recs), opts, w, nil)
	if werr := w.group.Wait(); err == nil {
		err = werr
	}
	if err != nil {
		return nil, err //nolint:wrapcheck // the renderer's own sentence
	}
	slices.SortFunc(w.files, func(a, b site.File) int { return strings.Compare(a.Path, b.Path) })
	out.files, out.written, out.pages = w.files, w.written, j.pagesOf(out.index, collections)
	return out, nil
}

func collectionsOf(recs map[string]record) map[string]bool {
	out := map[string]bool{}
	for p := range recs {
		out[path.Base(path.Dir(p))] = true
	}
	return out
}

// pagesOf counts the outputs that read content.
func (*job) pagesOf(index *siterender.Index, collections map[string]bool) int {
	pages, _ := contentOutputs(index, collections)
	return len(pages)
}

// contentOutputs are the outputs that read one of collections, and the
// templates that made them, each sorted.
func contentOutputs(index *siterender.Index, collections map[string]bool) (pages, templates []string) {
	pages, templates = []string{}, []string{}
	if index == nil {
		return pages, templates
	}
	for _, e := range index.Entries {
		if !slices.ContainsFunc(e.Inputs, func(in string) bool { return collections[siterender.CollectionOf(in)] }) {
			continue
		}
		pages = append(pages, e.Output)
		if !slices.Contains(templates, e.Source) {
			templates = append(templates, e.Source)
		}
	}
	slices.Sort(pages)
	slices.Sort(templates)
	return pages, templates
}

// check refuses a collection in both the release and a content folder, and
// more records than a render may hold.
func (j *job) check(recs map[string]record) error {
	mine := map[string]string{}
	for p := range recs {
		mine[path.Dir(p)] = p
	}
	for _, f := range j.trees.Source {
		if _, both := mine[path.Dir(f.Path)]; both {
			return &siterender.RenderError{Failures: []siterender.Failure{{
				File: f.Path, Message: fmt.Sprintf("the collection %s is in the release and in a content folder; keep it in one", path.Base(path.Dir(f.Path))),
			}}}
		}
	}
	return checkSize(recs)
}

// taken reports an address that a mount or a redirect answers.
func (j *job) taken(output string) bool {
	at := "/" + output
	short := strings.TrimSuffix(strings.TrimSuffix(at, "index.html"), ".html")
	for _, m := range j.folder.mounts {
		if strings.HasPrefix(at, m.Prefix) || strings.TrimSuffix(short, "/")+"/" == m.Prefix {
			return true
		}
	}
	if strings.HasPrefix(at, "/endpoints/") || strings.HasPrefix(at, "/endpoints.") {
		return true
	}
	return slices.ContainsFunc(j.trees.Redirects, func(rd site.Redirect) bool {
		return rd.From == at || strings.TrimSuffix(rd.From, "/") == strings.TrimSuffix(short, "/")
	})
}

// tree is the release's source with recs in its _data.
func (j *job) tree(ctx context.Context, recs map[string]record) fs.FS {
	entries := make([]sitefs.Entry, 0, len(j.trees.Source))
	byPath := make(map[string]site.File, len(j.trees.Source))
	for _, f := range j.trees.Source {
		byPath[f.Path] = f
		entries = append(entries, sitefs.Entry{Path: f.Path, Size: f.Size})
	}
	for p, rec := range recs {
		entries = append(entries, sitefs.Entry{Path: p, Size: int64(len(rec.Body))})
	}
	unstored := make(map[string][]byte, len(j.trees.Unstored))
	for _, in := range j.trees.Unstored {
		unstored[in.Path] = in.Body
	}
	return sitefs.New(entries, func(name string) ([]byte, error) {
		if rec, ok := recs[name]; ok {
			return slices.Clone(rec.Body), nil
		}
		if body, ok := unstored[name]; ok {
			return slices.Clone(body), nil
		}
		return j.r.Service.ReadStored(ctx, j.siteID, byPath[name]) //nolint:wrapcheck // the service's own sentence
	})
}

func changedBetween(a, b map[string]record) []string {
	out := map[string]bool{}
	for p, rec := range a {
		out[p] = b[p].Stamp != rec.Stamp
	}
	for p, rec := range b {
		out[p] = a[p].Stamp != rec.Stamp
	}
	maps.DeleteFunc(out, func(_ string, changed bool) bool { return !changed })
	return slices.Sorted(maps.Keys(out))
}

// settle renders good with as many of fresh as render, putting the rest in
// failed, and is the records it rendered with.
func (j *job) settle(ctx context.Context, good, fresh map[string]record, failed map[string]failure) (map[string]record, *result, error) {
	for {
		recs := maps.Clone(good)
		maps.Copy(recs, fresh)
		res, err := j.render(ctx, recs)
		bad, ok := errors.AsType[*siterender.RenderError](err)
		if !ok {
			return recs, res, err
		}
		if len(fresh) == 0 || j.renders >= maxRenders {
			return nil, nil, err
		}
		fresh = maps.Clone(fresh)
		if j.blame(bad, fresh, failed) {
			continue
		}
		paths := slices.Sorted(maps.Keys(fresh))
		if len(paths) == 1 {
			f := contentFailure(bad.Failures[0])
			f.Record = recordName(paths[0])
			failed[paths[0]] = failure{fresh[paths[0]].Stamp, f}
			fresh = nil
			continue
		}
		// No one record is named: find them by halves.
		half := map[string]record{}
		for _, p := range paths[:len(paths)/2] {
			half[p] = fresh[p]
			delete(fresh, p)
		}
		if good, _, err = j.settle(ctx, good, half, failed); err != nil {
			return nil, nil, err
		}
	}
}

// move renders a release that an environment is about to serve.
func (j *job) move(ctx context.Context, recs map[string]record) (*result, error) {
	if err := j.check(recs); err != nil {
		return nil, err
	}
	res, err := j.render(ctx, recs)
	return res, named(err)
}

// blame moves the fresh records a render named out of fresh, and reports
// whether there were any.
func (*job) blame(bad *siterender.RenderError, fresh map[string]record, failed map[string]failure) bool {
	found := false
	for _, f := range bad.Failures {
		rec, ok := fresh[f.Record]
		if !ok {
			continue
		}
		found = true
		failed[f.Record] = failure{rec.Stamp, contentFailure(f)}
		delete(fresh, f.Record)
	}
	return found
}

// writer stores what a render produces that is not stored already.
type writer struct {
	ctx      context.Context
	j        *job
	storedIn string
	source   map[string]site.File
	base     map[string]site.File
	cur      map[string]site.File
	group    *errgroup.Group
	mu       sync.Mutex
	files    []site.File
	written  int
}

func newWriter(ctx context.Context, j *job, id string, base []site.File) *writer {
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(parallelWrites)
	return &writer{
		ctx: gctx, j: j, storedIn: sitepath.RenderPrefix + id, group: g, cur: j.cur.byPath(),
		source: (&current{files: j.trees.Source}).byPath(), base: (&current{files: base}).byPath(),
	}
}

func (w *writer) add(f site.File, written bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.files = append(w.files, f)
	if written {
		w.written++
	}
	if limit := w.j.r.MaxFiles(); len(w.files) > limit {
		return &siterender.RenderError{Failures: []siterender.Failure{{Message: fmt.Sprintf("the site would serve more than the %d files sites.max_release_files allows", limit)}}}
	}
	return nil
}

// Put stores a rendered file, unless the environment serves it already.
func (w *writer) Put(name string, body []byte) error {
	sum := sha256.Sum256(body)
	digest := hex.EncodeToString(sum[:])
	for _, have := range []map[string]site.File{w.base, w.cur} {
		if f, ok := have[name]; ok && f.SHA256 == digest {
			return w.add(f, false)
		}
	}
	if w.j.dry {
		return w.measure(name, digest, len(body))
	}
	w.group.Go(func() error {
		f, err := w.j.r.Service.PutFile(w.ctx, w.j.siteID, w.storedIn, name, body)
		if err != nil {
			return err //nolint:wrapcheck // the service's own sentence
		}
		return w.add(*f, true)
	})
	return nil
}

// measure lists a rendered file a dry run would store, storing nothing.
func (w *writer) measure(name, digest string, size int) error {
	clean, err := sitepath.CleanPath(name)
	if err != nil {
		return fmt.Errorf("the render wrote %q: %w", name, err)
	}
	return w.add(site.File{Path: clean, SHA256: digest, ContentType: site.ServedType(clean), Size: int64(size)}, false)
}

// Copy serves a file of the release as it is.
func (w *writer) Copy(name string) error {
	f, ok := w.source[name]
	if !ok {
		return fmt.Errorf("the render copied %q, which is not in the release", name)
	}
	return w.add(f, false)
}

// Keep serves what the render started from already serves.
func (w *writer) Keep(name string) error {
	f, ok := w.base[name]
	if !ok {
		return fmt.Errorf("the render kept %q, which is not served", name)
	}
	return w.add(f, false)
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "render_" + hex.EncodeToString(b)
}

var _ Store = (*sitestore.Store)(nil)
