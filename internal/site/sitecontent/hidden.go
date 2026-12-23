package sitecontent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siterender"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
)

// A record is shown between two times (#3253). Outside them it is left out
// where the folder is listed, so no template can name it; and a page that
// showed it is dropped when its time ends even if the site then fails to
// render.

// read takes in a listed file's times.
func (f *folder) read(at string, file sitestore.ContentFile) {
	if file.Hidden {
		f.hidden[at] = true
	}
	if file.Next == nil || (f.next != nil && !file.Next.Before(*f.next)) {
		return
	}
	f.next = file.Next
	f.due = time.Now().Add(file.Next.Sub(file.At))
}

// ended are the records of a render that may no longer be shown: hidden now,
// deleted from the folders it was made with, or, in other folders, past the
// time they were read with. hid is whether time ended any.
func (f *folder) ended(s state) (gone []string, hid bool) {
	same := s.Mounts == mountsKey(f.mounts)
	for p, rec := range s.Records {
		file, there := f.files[p]
		switch {
		case there && file.Stamp == rec.Stamp:
			continue
		case f.hidden[p], !there && !same && rec.past(f.now()):
			hid = true
		case there || !same:
			continue
		}
		gone = append(gone, p)
	}
	slices.Sort(gone)
	return gone, hid
}

// past reports whether the record's time has ended.
func (r record) past(now time.Time) bool { return r.Until != nil && !r.Until.After(now) }

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// now is the database's clock when the folders were read, this replica's when
// they hold no file to have read it with.
func (f *folder) now() time.Time {
	if f.at.IsZero() {
		return time.Now()
	}
	return f.at
}

// failed is what an environment serves when its content did not render: what
// it served before, without what may no longer be shown. A site that does not
// render says why and waits for a change; a fault of ours is tried again.
func (r *Renderer) failed(ctx context.Context, e sitestore.ContentEnvironment, f *folder, cause error) error {
	keep, err := r.withdraw(ctx, e, f)
	if err != nil {
		return fmt.Errorf("render: %w; and dropping what may no longer be shown: %w", cause, err)
	}
	bad, renders := errors.AsType[*siterender.RenderError](cause)
	switch {
	case renders:
		keep.Failures, keep.Stamp = asFailures(bad), f.stamp
	case keep.ID == e.RenderID:
		return cause
	default:
		keep.Stamp = e.Stamp
	}
	keep.Next = f.next
	err = r.serve(ctx, e, keep)
	switch {
	case renders:
		return err
	case err != nil:
		return fmt.Errorf("render: %w; and serving what is left: %w", cause, err)
	}
	return cause
}

// withdraw is what an environment serves without the pages that read a record
// that may no longer be shown: each gives way to the release's own file at its
// address, or to nothing. It is what is served now when there are none.
func (r *Renderer) withdraw(ctx context.Context, e sitestore.ContentEnvironment, f *folder) (site.Rendering, error) {
	now := site.Rendering{ID: e.RenderID}
	cur, err := r.load(ctx, e.RenderID)
	if err != nil {
		return now, err
	}
	gone, hid := f.ended(cur.state)
	if len(gone) == 0 {
		return now, nil
	}
	if cur.Index == nil { // nothing says which pages read it
		return site.Rendering{Hid: true}, nil
	}
	index, dropped := cur.Index.Without(gone)
	own := r.ownFiles(ctx, e)
	files := make([]site.File, 0, len(cur.files))
	for _, file := range cur.files {
		if dropped[file.Path] {
			var ok bool
			if file, ok = own[file.Path]; !ok {
				continue
			}
		}
		files = append(files, file)
	}
	good, failed := maps.Clone(cur.Records), cur.Failed
	for _, p := range gone {
		delete(good, p)
	}
	pages, _ := contentOutputs(index, collectionsOf(good))
	render := sitestore.Render{
		ID: newID(), SiteID: e.SiteID, Records: len(good), Pages: len(pages), Files: files,
		// No release, so the next render starts from the release again.
		State: state{Mounts: cur.Mounts, Index: index, Records: good, Failed: failed},
	}
	if err := r.Store.SaveRender(ctx, render); err != nil {
		return now, err
	}
	slog.WarnContext(ctx, "sites: dropped the pages of records no longer shown, as the site did not render",
		"site", logsan.SanitizeForLog(e.Site), "environment", e.Name, "records", len(gone), "pages", len(dropped))
	return site.Rendering{ID: render.ID, Failures: failuresOf(failed), Hid: hid}, nil
}

// ownFiles is what the environment's release serves by itself, nothing when it
// cannot be read: a page is dropped either way.
func (r *Renderer) ownFiles(ctx context.Context, e sitestore.ContentEnvironment) map[string]site.File {
	rel, err := r.Store.Release(ctx, e.SiteID, e.Release)
	if err == nil {
		trees, terr := r.Service.Trees(ctx, e.SiteID, e.Site, rel)
		if terr == nil {
			return (&current{files: trees.Output}).byPath()
		}
		err = terr
	}
	slog.WarnContext(ctx, "sites: reading a release's own files failed", "site", logsan.SanitizeForLog(e.Site), "error", logsan.SanitizeForLog(err.Error()))
	return nil
}
