// Package sitecompare compares what two releases of a site serve (#3571): for
// each path whether it was added, removed, changed in whitespace alone or is
// different, with the first differing lines, and one page's whole diff.
//
// What it answers is page text, so each side is read as that side's files are:
// any release by the people who manage the site, and by anyone else only what an
// environment they can open serves now.
package sitecompare

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitepatch"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// What became of a path.
const (
	Different  = "different"
	Added      = "added"
	Removed    = "removed"
	Whitespace = "whitespace"
)

// Changes is every group of paths, in the order a comparison lists them: what
// needs reading first.
var Changes = []string{Different, Added, Removed, Whitespace}

const (
	// DefaultLimit is how many paths an answer lists when none is asked for.
	DefaultLimit = 25
	// MaxLimit is the most one answer lists.
	MaxLimit = 200
	// maxFileBytes is the largest file whose text is read; a larger one that
	// changed is different.
	maxFileBytes = 1 << 20
	// maxDiffBytes bounds one page's diff.
	maxDiffBytes = 256 << 10
	// parallelReads is how many paths are read at once, for every comparison
	// on this replica together, which bounds the memory they hold.
	parallelReads = 12
	// binaryNote and largeNote say why a file has no lines.
	binaryNote = "Not a text file: compared by its content's digest."
	largeNote  = "Over 1 MB: compared by its content's digest."
	// recordsNote says what a comparison with a release leaves out.
	recordsNote = "Pages made from content records are not compared, since one side is a release and records belong to an environment: name an environment on both sides to compare them."
)

// Sites is what the site service answers here.
type Sites interface {
	Find(ctx context.Context, ref string) (*site.Site, error)
	PermissionsOf(ctx context.Context, actor sitesvc.Actor, st *site.Site) (sitesvc.Permissions, error)
	Sees(ctx context.Context, actor sitesvc.Actor, st *site.Site, env string) (string, error)
	OpenableEnvironments(ctx context.Context, actor sitesvc.Actor, st *site.Site) ([]site.Environment, error)
	Denied(ctx context.Context, actor sitesvc.Actor, st *site.Site, denied error) error
	ReadStored(ctx context.Context, siteID string, f site.File) ([]byte, error)
}

// Releases is what the site store answers here.
type Releases interface {
	Release(ctx context.Context, siteID string, number int) (*site.Release, error)
	Tree(ctx context.Context, releaseID, tree string) ([]site.File, error)
	ServedRender(ctx context.Context, siteID, environment string, release int) ([]site.File, bool, error)
}

// Service compares.
type Service struct {
	Sites    Sites
	Releases Releases
	reads    chan struct{}
	held     memo
}

// New is a Service over the site service and its store.
func New(sites Sites, releases Releases) *Service {
	return &Service{Sites: sites, Releases: releases, reads: make(chan struct{}, parallelReads)}
}

// Side names one side of a comparison: a release by its number, or what an
// environment serves.
type Side struct {
	Site        string
	Environment string
	Release     int
}

// ParseSide reads "12", "dev", or either after another site's name and a slash,
// such as "harbor-footer/dev" for a branch of the site.
func ParseSide(siteRef, raw string) (Side, error) {
	out, what := Side{Site: siteRef}, strings.TrimSpace(raw)
	if i := strings.LastIndexByte(what, '/'); i > 0 {
		out.Site, what = strings.TrimPrefix(what[:i], site.RefPrefix), what[i+1:]
	}
	if what == "" {
		return out, nil
	}
	n, err := strconv.Atoi(what)
	if err == nil && n > 0 {
		out.Release = n
		return out, nil
	}
	env, _ := site.CanonicalEnvironment(what)
	if err == nil || site.ValidateEnvironment(env) != nil {
		return out, refused("%q is not a release number or an environment: give \"12\", \"dev\", or a branch's as \"<branch>/dev\"", raw)
	}
	out.Environment = env
	return out, nil
}

// named reports whether the side says what it is.
func (sd Side) named() bool { return sd.Release != 0 || sd.Environment != "" }

// Request asks for a comparison. An empty To is dev, an empty From the release
// To was made from.
type Request struct {
	From, To Side
	// PathPattern and Changes narrow the list, never the counts.
	PathPattern   string
	Changes       []string
	Limit, Offset int
}

// Compare compares two sides.
func (s *Service) Compare(ctx context.Context, actor sitesvc.Actor, req Request) (*Comparison, error) {
	if err := req.check(); err != nil {
		return nil, err
	}
	p, err := s.open(ctx, actor, req.From, req.To)
	if err != nil {
		return nil, err
	}
	all, err := s.classified(ctx, p)
	if err != nil {
		return nil, err
	}
	out := &Comparison{
		From: p.from.end(), To: p.to.end(), Counts: all.counts, LeftOut: p.leftOut(),
		RedirectsAdded:   site.MissingRedirects(p.to.rel.Redirects, p.from.rel.Redirects),
		RedirectsRemoved: site.MissingRedirects(p.from.rel.Redirects, p.to.rel.Redirects),
	}
	matched := make([]Page, 0, len(all.pages))
	for _, pg := range all.pages {
		if sitepatch.Matches(req.PathPattern, pg.Path) && (len(req.Changes) == 0 || slices.Contains(req.Changes, pg.Change)) {
			matched = append(matched, pg)
		}
	}
	start := min(req.Offset, len(matched))
	end := min(start+cmp.Or(req.Limit, DefaultLimit), len(matched))
	if out.Pages, out.Total = matched[start:end:end], len(matched); end < len(matched) {
		out.NextOffset = end
	}
	return out, nil
}

// check refuses what a list cannot be narrowed or paged by.
func (r *Request) check() error {
	if err := sitepatch.CheckPattern(r.PathPattern); err != nil {
		return refused("%s", err.Error())
	}
	for _, c := range r.Changes {
		if !slices.Contains(Changes, c) {
			return refused("change %q is one of %s", c, strings.Join(Changes, ", "))
		}
	}
	if r.Offset < 0 || r.Limit < 0 || r.Limit > MaxLimit {
		return refused("limit is 1 to %d, and offset is not negative", MaxLimit)
	}
	return nil
}

// identical is a path both sides serve alike, which a comparison only counts.
const identical = "identical"

// Page is the whole diff of one path as each side serves it.
func (s *Service) Page(ctx context.Context, actor sitesvc.Actor, from, to Side, path string) (*PageDiff, error) {
	name, err := sitesvc.CleanPath(path)
	if err != nil {
		return nil, refused("%s", err.Error())
	}
	p, err := s.open(ctx, actor, from, to)
	if err != nil {
		return nil, err
	}
	pg, text, err := s.whole(ctx, p, name)
	if err != nil {
		return nil, err
	}
	out := &PageDiff{
		From: p.from.end(), To: p.to.end(), Path: name, Change: pg.Change, Note: pg.Note,
		Diff: textpatch.UnifiedDiffLabeled(string(text[0]), string(text[1]), p.from.label(), p.to.label(), 0),
	}
	if len(out.Diff) > maxDiffBytes {
		cutAt := strings.LastIndexByte(out.Diff[:maxDiffBytes], '\n') + 1
		out.Diff, out.Truncated = strings.ToValidUTF8(out.Diff[:cmp.Or(cutAt, maxDiffBytes)], ""), true
	}
	return out, nil
}

// whole is one path of a pair and its text on each side, none for a path that
// is the same or has no lines.
func (s *Service) whole(ctx context.Context, p *pair, name string) (Page, [2][]byte, error) {
	var text [2][]byte
	from, hadIt := p.from.file(name)
	to, hasIt := p.to.file(name)
	pg := Page{Path: name, Change: Different}
	switch {
	case !hadIt && !hasIt:
		return pg, text, refused("neither %s nor %s serves %q. %s", p.from.label(), p.to.label(), name, p.leftOut())
	case !hadIt:
		pg.Change, from = Added, site.File{Path: name, ContentType: to.ContentType}
	case !hasIt:
		pg.Change, to = Removed, site.File{Path: name, ContentType: from.ContentType}
	case from.SHA256 == to.SHA256:
		pg.Change = identical
		return pg, text, nil
	}
	if pg.Note = noLines(from, to); pg.Note != "" {
		return pg, text, nil
	}
	text, err := s.both(ctx, p, from, to)
	if err == nil && pg.Change == Different && contrast(text[0], text[1], formOf(to.ContentType)) == nil {
		pg.Change = Whitespace
	}
	return pg, text, err
}

// opened is one side, its files read for someone who may read them.
type opened struct {
	st    *site.Site
	env   string
	rel   *site.Release
	files []site.File
}

func (o *opened) end() End { return End{Site: o.st.Name, Environment: o.env, Release: o.rel.Number} }

func (o *opened) label() string {
	if o.env != "" {
		return fmt.Sprintf("%s %s (release %d)", o.st.Name, o.env, o.rel.Number)
	}
	return fmt.Sprintf("%s release %d", o.st.Name, o.rel.Number)
}

func (o *opened) file(name string) (site.File, bool) {
	i := slices.IndexFunc(o.files, func(f site.File) bool { return f.Path == name })
	if i < 0 {
		return site.File{}, false
	}
	return o.files[i], true
}

// pair is both sides of a comparison.
type pair struct{ from, to *opened }

// served reports whether both sides are what an environment serves, records
// and all.
func (p *pair) served() bool { return p.from.env != "" && p.to.env != "" }

// leftOut says what the pair does not compare, "" for nothing.
func (p *pair) leftOut() string {
	if !p.served() && (hasContent(p.from.st) || hasContent(p.to.st)) {
		return recordsNote
	}
	return ""
}

func hasContent(st *site.Site) bool {
	return slices.ContainsFunc(st.Environments, func(e site.Environment) bool { return st.HasContent(e.Name) })
}

// open reads both sides as actor.
func (s *Service) open(ctx context.Context, actor sitesvc.Actor, from, to Side) (*pair, error) {
	target := to
	if !to.named() {
		target.Environment = site.EnvDev
	}
	t, tManages, err := s.side(ctx, actor, target)
	if err != nil {
		return nil, err
	}
	base := from
	if !from.named() {
		// The release before it is its own site's.
		base = Side{Site: to.Site, Release: cmp.Or(t.rel.Base, t.rel.Number-1)}
		if base.Release < 1 {
			return nil, refused("release %d has no earlier release to compare with", t.rel.Number)
		}
	}
	f, fManages, err := s.side(ctx, actor, base)
	if err != nil {
		return nil, err
	}
	p := &pair{from: f, to: t}
	if err := s.fill(ctx, f, fManages, p.served()); err != nil {
		return nil, err
	}
	return p, s.fill(ctx, t, tManages, p.served())
}

// side finds one side's release for someone who may read it: any release for
// the people who manage the site, and otherwise only what an environment they
// can open serves now, so a number alone opens nothing.
func (s *Service) side(ctx context.Context, actor sitesvc.Actor, sd Side) (o *opened, manages bool, err error) {
	st, err := s.Sites.Find(ctx, sd.Site)
	if err != nil {
		return nil, false, fmt.Errorf("comparing site %q: %w", sd.Site, err)
	}
	perms, err := s.Sites.PermissionsOf(ctx, actor, st)
	if err != nil {
		return nil, false, fmt.Errorf("reading who may compare %s: %w", st.Name, err)
	}
	if !perms.Manage {
		if err := s.mayRead(ctx, actor, st, sd); err != nil {
			return nil, false, err
		}
	}
	number := sd.Release
	if sd.Environment != "" {
		env := st.Environment(sd.Environment)
		if env == nil {
			return nil, false, fmt.Errorf("environment %q: %w", sd.Environment, site.ErrNoEnvironment)
		}
		if number = env.Release; number == 0 {
			return nil, false, refused("environment %q of %s serves no release yet", sd.Environment, st.Name)
		}
	}
	rel, err := s.Releases.Release(ctx, st.ID, number)
	if err != nil {
		return nil, false, fmt.Errorf("release %d of %s: %w", number, st.Name, err)
	}
	if rel.Pruned {
		return nil, false, &sitesvc.RefusedError{Err: site.ErrPruned, Msg: fmt.Sprintf("release %d was removed by the release limit, so it cannot be compared", number)}
	}
	return &opened{st: st, env: sd.Environment, rel: rel}, perms.Manage, nil
}

// mayRead refuses a side that someone who does not manage the site cannot read.
func (s *Service) mayRead(ctx context.Context, actor sitesvc.Actor, st *site.Site, sd Side) error {
	var open bool
	if sd.Environment != "" {
		sees, err := s.Sites.Sees(ctx, actor, st, sd.Environment)
		if err != nil {
			return fmt.Errorf("reading who may open %s: %w", sd.Environment, err)
		}
		open = sees != ""
	} else {
		envs, err := s.Sites.OpenableEnvironments(ctx, actor, st)
		if err != nil {
			return fmt.Errorf("reading the environments of %s: %w", st.Name, err)
		}
		open = slices.ContainsFunc(envs, func(e site.Environment) bool { return e.Release == sd.Release })
	}
	if !open {
		return s.Sites.Denied(ctx, actor, st, fmt.Errorf("site %q is compared by the people who manage it, and by others only between the environments they can open: %w", st.Name, site.ErrNotAllowed))
	}
	return nil
}

// fill reads a side's files: as its environment serves them, records and all,
// or the release's own. A source map the release keeps private is left out for
// someone who does not manage the site, as the site itself hides it.
func (s *Service) fill(ctx context.Context, o *opened, manages, served bool) error {
	var ok bool
	var err error
	if served {
		o.files, ok, err = s.Releases.ServedRender(ctx, o.st.ID, o.env, o.rel.Number)
	}
	if err == nil && !ok {
		o.files, err = s.Releases.Tree(ctx, o.rel.ID, site.TreeOutput)
	}
	if err != nil {
		return fmt.Errorf("reading the files of %s: %w", o.label(), err)
	}
	if o.rel.PrivateMaps && !manages {
		o.files = slices.DeleteFunc(slices.Clone(o.files), func(f site.File) bool { return strings.HasSuffix(f.Path, ".map") })
	}
	return nil
}

// classified is every path that is not the same, in the order it is listed.
type classified struct {
	counts Counts
	pages  []Page
}

// classified compares every file of a pair, or gives what the last comparison
// of the same files found: a page of the list asks again.
func (s *Service) classified(ctx context.Context, p *pair) (*classified, error) {
	key := p.key()
	if c := s.held.get(key); c != nil {
		return c, nil
	}
	changed, added, removed := site.DiffFiles(p.from.files, p.to.files)
	was, is := byPath(p.from.files), byPath(p.to.files)
	compared := make([]Page, len(changed))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(parallelReads)
	for i, name := range changed {
		g.Go(func() (err error) {
			compared[i], err = s.compareOne(gctx, p, was[name], is[name])
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("comparing the pages of %s: %w", p.to.st.Name, err)
	}
	pages := compared
	for _, name := range added {
		pages = append(pages, Page{Path: name, Change: Added})
	}
	for _, name := range removed {
		pages = append(pages, Page{Path: name, Change: Removed})
	}
	slices.SortStableFunc(pages, func(a, b Page) int {
		return cmp.Compare(slices.Index(Changes, a.Change), slices.Index(Changes, b.Change))
	})
	out := &classified{pages: pages, counts: Counts{Added: len(added), Removed: len(removed), Identical: len(is) - len(added) - len(changed)}}
	for _, pg := range pages {
		switch pg.Change {
		case Different:
			out.counts.Different++
		case Whitespace:
			out.counts.Whitespace++
		}
	}
	s.held.put(key, out)
	return out, nil
}

// compareOne compares a file both sides serve with other content.
func (s *Service) compareOne(ctx context.Context, p *pair, was, is site.File) (Page, error) {
	out := Page{Path: is.Path, Change: Different, Note: noLines(was, is)}
	if out.Note != "" {
		return out, nil
	}
	text, err := s.both(ctx, p, was, is)
	if err != nil {
		return out, err
	}
	if out.Excerpt = contrast(text[0], text[1], formOf(is.ContentType)); out.Excerpt == nil {
		out.Change = Whitespace
	}
	return out, nil
}

// noLines says why two files are compared by digest alone, "" when they are not.
func noLines(was, is site.File) string {
	switch {
	case !contenttype.IsTextual(was.ContentType) || !contenttype.IsTextual(is.ContentType):
		return binaryNote
	case was.Size > maxFileBytes || is.Size > maxFileBytes:
		return largeNote
	}
	return ""
}

// both reads a file's text on each side, none for a side that has no such file,
// waiting for a turn: what is read at once is bounded for the replica.
func (s *Service) both(ctx context.Context, p *pair, was, is site.File) (text [2][]byte, err error) {
	select {
	case s.reads <- struct{}{}:
		defer func() { <-s.reads }()
	case <-ctx.Done():
		return text, fmt.Errorf("comparing %s: %w", is.Path, ctx.Err())
	}
	if text[0], err = s.read(ctx, p.from, was); err == nil {
		text[1], err = s.read(ctx, p.to, is)
	}
	return text, err
}

func (s *Service) read(ctx context.Context, o *opened, f site.File) ([]byte, error) {
	if f.SHA256 == "" {
		return nil, nil // the side has no such file
	}
	body, err := s.Sites.ReadStored(ctx, o.st.ID, f)
	if err != nil {
		return nil, fmt.Errorf("comparing %s with %s: %w", f.Path, o.label(), err)
	}
	return body, nil
}

// key names the files of a pair: the same files compare the same, whoever asks.
func (p *pair) key() string {
	h := sha256.New()
	for _, o := range []*opened{p.from, p.to} {
		_, _ = fmt.Fprintf(h, "%q %d\n", o.st.ID, len(o.files))
		for _, f := range o.files {
			_, _ = fmt.Fprintf(h, "%q %s %q\n", f.Path, f.SHA256, f.ContentType)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func byPath(files []site.File) map[string]site.File {
	out := make(map[string]site.File, len(files))
	for _, f := range files {
		out[f.Path] = f
	}
	return out
}

func refused(format string, args ...any) error {
	return &sitesvc.RefusedError{Msg: fmt.Sprintf(format, args...)}
}
