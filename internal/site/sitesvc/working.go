package sitesvc

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siterender"
)

// Working is what an environment serves, as someone may read it (#3388).
type Working struct {
	Site    *site.Site
	Env     *site.Environment
	Release *site.Release
	// Files are what the reader reads: the source for someone who manages the
	// site, and otherwise what is served, which Output is for everyone.
	Files, Output []site.File
	// Index is what each output read, nil for a release that is served as it
	// was published, or for someone who does not manage the site.
	Index   *siterender.Index
	Manages bool
}

// Working opens the environment a reference names.
func (s *Service) Working(ctx context.Context, actor Actor, ref site.Ref) (*Working, error) {
	st, err := s.Find(ctx, ref.Site)
	if err != nil {
		return nil, err
	}
	tree, err := s.readableTree(ctx, actor, st, ref.Environment)
	if err != nil {
		return nil, err
	}
	t, err := s.treeOf(ctx, st, ref.Environment, tree)
	if err != nil {
		return nil, err
	}
	w := &Working{Site: st, Env: t.env, Release: t.rel, Files: t.files, Output: t.files, Manages: tree == site.TreeSource}
	if !w.Manages {
		return w, nil
	}
	if w.Output, err = s.servedFiles(ctx, st, t.env, t.rel, site.TreeOutput); err != nil {
		return nil, err
	}
	if t.rel.Rendered {
		w.Index, err = s.readIndex(ctx, st.ID, t.rel)
	}
	return w, err
}

// Rendered is one page made with a change that is not published.
type Rendered struct {
	// Body is the page, nil when the change leaves the site without it.
	Body []byte
	// Files are what the site would serve, and Bodies those of them that are
	// not stored: the page, and what can be shown in it.
	Files  []site.File
	Bodies map[string][]byte
}

// RenderPage makes one page as a publish of req would, and stores nothing. Of
// the other files it makes, those shows takes are kept: a template can make
// thousands of pages, which are measured only.
func (s *Service) RenderPage(ctx context.Context, actor Actor, req PublishRequest, page string, shows func(contentType string, size int) bool) (*Rendered, error) {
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
	p := publication{st: st, env: env, req: req, built: built, base: base}
	if p.meta, err = s.releaseMeta(ctx, st); err != nil {
		return nil, err
	}
	whole := built.Source()
	out := &Rendered{Files: whole, Bodies: map[string][]byte{}}
	for _, in := range built.Inputs {
		out.Bodies[in.Path] = in.Body
	}
	if fsys := s.treeFS(ctx, st.ID, whole, built.Inputs); siterender.Active(fsys) {
		one := *base
		one.Index = base.Index.Only(page)
		p.base = &one
		sink := s.newOutputSink(ctx, p, whole, true)
		sink.bodies, sink.page, sink.shows = out.Bodies, page, shows
		if _, err := s.render(ctx, renderJob{fsys, whole}, p, sink); err != nil {
			return nil, err
		}
		out.Files = sink.output()
	}
	out.Body, err = s.renderedFile(ctx, st.ID, out, page)
	return out, err
}

func (s *Service) renderedFile(ctx context.Context, siteID string, r *Rendered, name string) ([]byte, error) {
	if body, ok := r.Bodies[name]; ok {
		return body, nil
	}
	for _, f := range r.Files {
		if f.Path == name {
			return s.ReadStored(ctx, siteID, f)
		}
	}
	return nil, nil
}
