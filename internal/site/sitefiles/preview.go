package sitefiles

import (
	"context"
	"encoding/base64"
	"errors"
	"path"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siterefs"
	"github.com/txn2/mcp-data-platform/internal/site/siterender"
	"github.com/txn2/mcp-data-platform/internal/site/siteshown"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// PreviewRequest is a file with a change that is not saved.
type PreviewRequest struct {
	Path    string `json:"path" example:"css/site.css"`
	Content string `json:"content"`
	// Page is the page to show, one of the pages that use the file; the
	// first of them without it.
	Page string `json:"page,omitempty" example:"index.html"`
}

// Preview is a page made with that change.
type Preview struct {
	// Page is the page shown, absent when no page uses the file or the change
	// leaves the site without it, which Deleted says.
	Page    *Page `json:"page,omitempty"`
	Deleted bool  `json:"deleted,omitempty"`
	// HTML is the page in one piece: its styles, pictures and fonts are in it.
	// It is written by the people who manage the site, so it is shown in a
	// frame with an empty sandbox. Its scripts do not run there, which
	// Scripts says.
	HTML    string `json:"html"`
	Scripts bool   `json:"scripts,omitempty"`
	// LeftOut is how many styles, pictures and fonts of the page are not in
	// HTML, because they are too large for it or could not be read.
	LeftOut int `json:"left_out,omitempty" example:"2"`
	// Failures say why the page cannot be made, with the file and the line.
	Failures []siterender.Failure `json:"failures"`
}

// maxNested is how deep styles that import styles are followed.
const maxNested = 4

// Preview makes a page with a change to a file of dev, and saves nothing.
func (s *Service) Preview(ctx context.Context, actor sitesvc.Actor, ref string, req PreviewRequest) (*Preview, error) {
	if len(req.Content) > maxText {
		return nil, refuse("A file of more than 2 MB has no preview.")
	}
	w, err := s.open(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	out := &Preview{Failures: []siterender.Failure{}}
	page, err := s.shown(ctx, w, req)
	if err != nil || page == "" {
		return out, err
	}
	got, err := s.Sites.RenderPage(ctx, actor, sitesvc.PublishRequest{
		Site: ref, Environment: site.EnvDev, Base: w.Release.Number, Files: []sitesvc.InputFile{{Path: req.Path, Body: []byte(req.Content)}},
	}, page, siteshown.Room())
	if failed, ok := errors.AsType[*siterender.RenderError](err); ok {
		out.Failures = failed.Failures
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if got.Body == nil {
		out.Deleted = true
		return out, nil
	}
	shown := Page{Path: page, Address: addressOf(page)}
	out.Page, out.Scripts = &shown, strings.Contains(strings.ToLower(string(got.Body)), "<script")
	in := &inliner{s: s, siteID: w.Site.ID, got: got, files: map[string]bool{}, stored: map[string]site.File{}, read: map[string][]byte{}, left: map[string]bool{}}
	for _, f := range got.Files {
		in.files[f.Path], in.stored[f.Path] = true, f
	}
	out.HTML = in.text(ctx, page, string(got.Body))
	out.LeftOut = len(in.left)
	return out, nil
}

// shown is the page to make: the one asked for, the one the file becomes, or
// the first that uses it.
func (s *Service) shown(ctx context.Context, w *sitesvc.Working, req PreviewRequest) (string, error) {
	if req.Page != "" {
		return strings.TrimPrefix(req.Page, slash), nil
	}
	if path.Ext(req.Path) == htmlExt && !strings.HasPrefix(req.Path, "_") {
		return req.Path, nil
	}
	for out, from := range sourcesOf(w) {
		if from == req.Path && path.Ext(out) == htmlExt {
			return out, nil
		}
	}
	g, err := s.graphOf(ctx, w)
	if err != nil {
		return "", err
	}
	if pages := g.using(w, req.Path); len(pages) > 0 {
		return pages[0], nil
	}
	return "", nil
}

// inliner puts the files a page shows into its text.
type inliner struct {
	s      *Service
	siteID string
	got    *sitesvc.Rendered
	files  map[string]bool
	stored map[string]site.File
	// read are the files read so far, each once.
	read map[string][]byte
	// left are the files the page is shown without.
	left map[string]bool
	// size is what the files take in the page so far, and depth how many
	// styles are open.
	size, depth int
}

func (in *inliner) text(ctx context.Context, name, text string) string {
	var b strings.Builder
	at := 0
	for _, r := range siterefs.Find(name, text) {
		data := in.data(ctx, resolve(in.files, r.Address(slash+name)))
		if data == "" {
			continue
		}
		_, _ = b.WriteString(text[at:r.Start])
		_, _ = b.WriteString(data)
		at = r.End
	}
	_, _ = b.WriteString(text[at:])
	return b.String()
}

// data is a style, picture or font as an address that holds it, "" for any
// other file, and for one the page is shown without.
func (in *inliner) data(ctx context.Context, name string) string {
	f, ok := in.stored[name]
	if !ok || !siteshown.In(f.ContentType) {
		return ""
	}
	kind, _, _ := strings.Cut(f.ContentType, ";")
	style := kind == "text/css"
	body, ok := in.body(ctx, name, f, style)
	if !ok {
		in.left[name] = true
		return ""
	}
	if style {
		delete(in.stored, name) // a style that imports itself ends here
		in.depth++
		body = []byte(in.text(ctx, name, string(body)))
		in.depth--
		in.stored[name] = f
	}
	return "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(body)
}

// body is a file's content, once there is room for it in the page. A file in a
// style is encoded again with that style, so it takes a third more for each
// style that is open.
func (in *inliner) body(ctx context.Context, name string, f site.File, style bool) ([]byte, bool) {
	takes := base64.StdEncoding.EncodedLen(int(min(f.Size, siteshown.Max)))
	for range in.depth {
		takes = base64.StdEncoding.EncodedLen(takes)
	}
	if f.Size > siteshown.MaxFile || in.size+takes > siteshown.Max || style && in.depth == maxNested {
		return nil, false
	}
	body, ok := in.read[name]
	if !ok {
		var err error
		if body, ok = in.got.Bodies[name]; !ok {
			if body, err = in.s.Sites.ReadStored(ctx, in.siteID, f); err != nil {
				return nil, false
			}
		}
		in.read[name] = body
	}
	in.size += takes
	return body, true
}
