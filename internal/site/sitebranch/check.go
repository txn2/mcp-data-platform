package sitebranch

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// maxListed bounds each list a check answers; its total says how many there
// are.
const maxListed = 500

// What happened to a file on the original since the branch started.
const (
	ThereChanged = "changed"
	ThereAdded   = "added"
	ThereRemoved = "removed"
)

// What the branch's newest release holds of a file the original changed.
const (
	// HereChanged is a file the branch changed too, to something else.
	HereChanged = "changed"
	// HereUnchanged is the file as it was when the branch started.
	HereUnchanged = "unchanged"
	// HereMissing is a file the branch does not have.
	HereMissing = "missing"
	// HereStill is a file the original removed and the branch still has.
	HereStill = "still_here"
	// HereSame is a file that is the same in both: the change was copied.
	HereSame = "same"
)

// Change is a file the original changed since the branch started, and how the
// branch holds it.
type Change struct {
	Path  string `json:"path" example:"about.html"`
	There string `json:"there" enums:"changed,added,removed" example:"changed"`
	Here  string `json:"here" enums:"changed,unchanged,missing,still_here,same" example:"changed"`
}

// MissingPage is a page the original serves that the branch neither has nor
// redirects.
type MissingPage struct {
	Page string `json:"page" example:"/team/"`
	// RedirectTo is the page suggested for it, "" when none fits.
	RedirectTo string `json:"redirect_to" example:"/about/team/"`
	// Similar is a page of the branch with the same name, "" for none (#3394).
	Similar string `json:"similar,omitempty" example:"/about/team"`
	// Chosen is where a person chose that it leads once the branch is
	// released.
	Chosen string `json:"chosen,omitempty" example:"/about/team"`
	// LeftGone is true for a page a person chose to leave without one.
	LeftGone bool `json:"left_gone"`
}

// Check compares an open branch with its original as it stands now.
type Check struct {
	Branch string `json:"branch"`
	// BranchRelease is the release compared: what the branch's dev serves.
	BranchRelease int    `json:"branch_release" example:"18"`
	Original      string `json:"original"`
	// StartRelease is the original's release the branch is compared from, and
	// OriginalRelease the one its OriginalEnvironment serves now.
	StartRelease        int       `json:"start_release" example:"82"`
	OriginalRelease     int       `json:"original_release" example:"86"`
	OriginalEnvironment string    `json:"original_environment" example:"prod"`
	StartedAt           time.Time `json:"started_at"`
	// DevRelease is the release of the original's dev when it is newer than
	// the one compared: work not promoted yet, which releasing the branch
	// replaces in dev.
	DevRelease int `json:"dev_release,omitempty" example:"88"`
	// Waiting is that release, with who made it and what they said.
	Waiting *Waiting `json:"waiting,omitempty"`
	// CanRelease is whether the reader manages the original too, and
	// OriginalOwner who can say so when they do not.
	CanRelease    bool   `json:"can_release"`
	OriginalOwner string `json:"original_owner" example:"jordan@example.com"`
	// Changes are the files the original changed since the branch started.
	// Releasing replaces them with the branch's.
	Changes      []Change `json:"changes"`
	ChangesTotal int      `json:"changes_total" example:"3"`
	// Missing are the original's pages the branch has no page or redirect for.
	Missing      []MissingPage `json:"missing_pages"`
	MissingTotal int           `json:"missing_total" example:"2"`
}

// Check compares an open branch with its original, for someone who manages the
// branch. Someone who manages the original too compares source files; anyone
// else compares the files it serves.
func (s *Service) Check(ctx context.Context, actor sitesvc.Actor, ref string) (*Check, error) {
	st, err := s.open(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	orig, err := s.Sites.Find(ctx, st.Branch.OriginalID)
	if err != nil {
		return nil, err
	}
	now := current(orig)
	manage, err := s.sees(ctx, actor, orig, now.Name)
	if err != nil {
		return nil, err
	}
	out := &Check{
		Branch: st.Name, BranchRelease: devRelease(st), Original: orig.Name, StartRelease: st.Branch.StartRelease,
		OriginalRelease: now.Release, OriginalEnvironment: now.Name, StartedAt: st.Branch.CreatedAt, Changes: []Change{}, Missing: []MissingPage{},
		CanRelease: manage, OriginalOwner: orig.OwnerEmail,
	}
	if dev := devRelease(orig); manage && dev > now.Release && dev > out.StartRelease {
		out.DevRelease = dev
		rel, err := s.Sites.Store.Release(ctx, orig.ID, dev)
		if err != nil {
			return nil, err
		}
		out.Waiting = &Waiting{Release: dev, Note: rel.Note, CreatedBy: rel.CreatedBy, CreatedAt: rel.CreatedAt}
	}
	if err := s.changes(ctx, st, orig, manage, out); err != nil {
		return nil, err
	}
	if out.Missing, err = s.missing(ctx, st, orig, now); err != nil {
		return nil, err
	}
	out.ChangesTotal, out.MissingTotal = len(out.Changes), len(out.Missing)
	out.Changes = out.Changes[:min(maxListed, len(out.Changes))]
	out.Missing = out.Missing[:min(maxListed, len(out.Missing))]
	return out, nil
}

// sees reports whether actor manages the original, refusing someone who could
// not open the environment compared: a branch shared with them says nothing of
// what the original published since.
func (s *Service) sees(ctx context.Context, actor sitesvc.Actor, orig *site.Site, env string) (manage bool, err error) {
	p, err := s.Sites.PermissionsOf(ctx, actor, orig)
	if err != nil || p.Manage {
		return p.Manage, err
	}
	open, err := s.Sites.OpenableEnvironments(ctx, actor, orig)
	if err != nil {
		return false, err
	}
	if !slices.ContainsFunc(open, func(e site.Environment) bool { return e.Name == env }) {
		return false, notAllowed("Comparing with %s needs access to it. Ask its owner, %s.", orig.Name, orig.OwnerEmail)
	}
	return false, nil
}

// current is the environment whose visitors a release would reach: prod, or
// dev on a site nothing was promoted on.
func current(orig *site.Site) site.Environment {
	for _, name := range []string{site.EnvProd, site.EnvDev} {
		if env := orig.Environment(name); env != nil && env.Release != 0 {
			return *env
		}
	}
	return site.Environment{Name: site.EnvProd}
}

// changes compares the original's release the branch started from with the one
// it serves now, and each file that differs with the branch's newest release.
// An original serving the release the branch started from, or one before it,
// has changed nothing since.
func (s *Service) changes(ctx context.Context, st, orig *site.Site, manage bool, out *Check) error {
	if out.OriginalRelease <= out.StartRelease {
		return nil
	}
	tree := site.TreeOutput
	if manage {
		tree = site.TreeSource
	}
	start, err := s.filesAt(ctx, orig, out.StartRelease, tree)
	if err != nil {
		return err
	}
	now, err := s.filesAt(ctx, orig, out.OriginalRelease, tree)
	if err != nil {
		return err
	}
	here, err := s.filesAt(ctx, st, out.BranchRelease, tree)
	if err != nil {
		return err
	}
	changed, added, removed := site.DiffFiles(start, now)
	was, is, mine := digests(start), digests(now), digests(here)
	for there, paths := range map[string][]string{ThereChanged: changed, ThereAdded: added, ThereRemoved: removed} {
		for _, p := range paths {
			out.Changes = append(out.Changes, Change{Path: p, There: there, Here: holds(was[p], is[p], mine[p])})
		}
	}
	slices.SortFunc(out.Changes, func(a, b Change) int { return strings.Compare(a.Path, b.Path) })
	return nil
}

// holds is how a branch holds a file the original changed, from the file's
// digests when the branch started, on the original now, and on the branch;
// "" is no such file. A file the branch changed, added or removed since it
// started is changed here too, which a copy replaces only when asked (#3083).
func holds(was, is, mine string) string {
	switch {
	case mine == is:
		return HereSame
	case mine != was:
		return HereChanged
	case mine == "":
		return HereMissing
	case is == "":
		return HereStill
	}
	return HereUnchanged
}

func digests(files []site.File) map[string]string {
	out := make(map[string]string, len(files))
	for _, f := range files {
		out[f.Path] = f.SHA256
	}
	return out
}

// filesAt is one tree of a site's release with its redirects, headers and
// application contract as the files they are edited as; none for release 0.
func (s *Service) filesAt(ctx context.Context, st *site.Site, number int, tree string) ([]site.File, error) {
	if number == 0 {
		return []site.File{}, nil
	}
	rel, err := s.Sites.Store.Release(ctx, st.ID, number)
	if err != nil {
		return nil, err
	}
	if rel.Pruned {
		return nil, refused("release %d of %s was removed by the release limit, so it cannot be compared", number, st.Name)
	}
	if !rel.Rendered {
		tree = site.TreeOutput
	}
	files, err := s.Sites.Store.Tree(ctx, rel.ID, tree)
	if err != nil {
		return nil, err
	}
	for _, name := range []string{site.RedirectsFile, site.HeadersFile, site.ApplicationFile} {
		if text, _, present := rel.DataFile(name); present {
			sum := sha256.Sum256([]byte(text))
			files = append(files, site.File{Path: name, SHA256: hex.EncodeToString(sum[:])})
		}
	}
	return files, nil
}

// pages is what a site's environment answers: the files it serves, pages from
// content included, and its redirects.
type pages struct {
	files     map[string]bool
	redirects []site.Redirect
}

func (s *Service) pagesOf(ctx context.Context, st *site.Site, env site.Environment) (pages, error) {
	out := pages{files: map[string]bool{}}
	if env.Release == 0 {
		return out, nil
	}
	rel, err := s.Sites.Store.Release(ctx, st.ID, env.Release)
	if err != nil {
		return out, err
	}
	files, rendered, err := s.Sites.Store.ServedRender(ctx, st.ID, env.Name, env.Release)
	if err == nil && !rendered {
		files, err = s.Sites.Store.Files(ctx, rel.ID)
	}
	if err != nil {
		return out, err
	}
	for _, f := range files {
		out.files[f.Path] = true
	}
	out.redirects = rel.Redirects
	return out, nil
}

// answers reports whether an address of the site answers with a page or a
// redirect, by the rules the serving layer answers with.
func (p pages) answers(address string) bool {
	if p.resolves(address) {
		return true
	}
	to, status, ok := site.MatchRedirect(p.redirects, path.Clean(address))
	if !ok || status != http.StatusOK {
		return ok
	}
	name, _, _ := strings.Cut(to, "?")
	return p.resolves(name)
}

func (p pages) resolves(address string) bool {
	_, ok := site.ResolvePath(p.files, path.Clean(address), strings.HasSuffix(address, slash))
	return ok
}

const (
	slash        = "/"
	indexFile    = "index.html"
	notFoundFile = "404.html"
	htmlExt      = ".html"
)

// addresses is where each page of the site is opened, sorted.
func (p pages) addresses() []string {
	out := []string{}
	for name := range p.files {
		if path.Ext(name) != htmlExt || name == notFoundFile {
			continue
		}
		if dir, ok := strings.CutSuffix(name, indexFile); ok && (dir == "" || strings.HasSuffix(dir, slash)) {
			name = dir
		}
		out = append(out, slash+name)
	}
	slices.Sort(out)
	return out
}

// missing is the pages the original serves that the branch's dev answers with
// neither a page nor a redirect.
func (s *Service) missing(ctx context.Context, st, orig *site.Site, now site.Environment) ([]MissingPage, error) {
	there, err := s.pagesOf(ctx, orig, now)
	if err != nil {
		return nil, err
	}
	here, err := s.pagesOf(ctx, st, *cmp.Or(st.Environment(site.EnvDev), &site.Environment{}))
	if err != nil {
		return nil, err
	}
	gone, err := s.Store.LeftGone(ctx, st.ID)
	if err != nil {
		return nil, err
	}
	chosen, err := s.Store.ChosenRedirects(ctx, st.ID)
	if err != nil {
		return nil, err
	}
	out := []MissingPage{}
	near, similar := here.byName(), here.similar()
	for _, page := range there.addresses() {
		if !here.answers(page) {
			out = append(out, MissingPage{Page: page, RedirectTo: here.nearest(page, near), LeftGone: slices.Contains(gone, page), Similar: similar(page), Chosen: chosen[page]})
		}
	}
	return out, nil
}

// byName is each page of the site by the last part of its address, the
// shortest address for a name two pages have.
func (p pages) byName() map[string]string {
	out := map[string]string{}
	for _, a := range p.addresses() {
		name := lastPart(a)
		if had, ok := out[name]; !ok || len(a) < len(had) {
			out[name] = a
		}
	}
	return out
}

func lastPart(address string) string { return strings.TrimSuffix(path.Base(address), htmlExt) }

// nearest is the page suggested for one the site does not have: the page of
// its name elsewhere, then the nearest section above it, then the home page.
func (p pages) nearest(page string, byName map[string]string) string {
	if to, ok := byName[lastPart(page)]; ok {
		return to
	}
	for dir := path.Dir(path.Clean(page)); dir != slash; dir = path.Dir(dir) {
		if p.resolves(dir + slash) {
			return dir + slash
		}
	}
	if page != slash && p.resolves(slash) {
		return slash
	}
	return ""
}

// PageRedirect is a redirect for one missing page.
type PageRedirect struct {
	Page string `json:"page" example:"/team/"`
	To   string `json:"to" example:"/about/team/"`
}

// AddRedirects publishes redirects into the branch's dev, as a release whose
// _redirects file holds them before the rules it had.
func (s *Service) AddRedirects(ctx context.Context, actor sitesvc.Actor, ref string, in []PageRedirect) (*sitesvc.Published, error) {
	st, err := s.open(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	dev := devRelease(st)
	if dev == 0 {
		return nil, refused("%s has no release yet: publish its files first", st.Name)
	}
	return s.publishRedirects(ctx, actor, sitesvc.PublishRequest{
		Site: st.ID, Base: dev, Source: "missing pages", Note: fmt.Sprintf("Redirects for %d pages of %s", len(in), st.Branch.Original),
	}, in)
}

// Redirect publishes redirects into the dev of any site (#3386), as
// AddRedirects does for a branch. base is the release the person saw.
func (s *Service) Redirect(ctx context.Context, actor sitesvc.Actor, ref string, base int, in []PageRedirect) (*sitesvc.Published, error) {
	st, _, err := s.Sites.PublishTarget(ctx, actor, ref, site.EnvDev)
	if err != nil {
		return nil, err
	}
	note := "Added a redirect"
	if len(in) != 1 {
		note = fmt.Sprintf("Added %d redirects", len(in))
	}
	return s.publishRedirects(ctx, actor, sitesvc.PublishRequest{Site: st.ID, Base: base, Source: "check addresses", Note: note}, in)
}

// publishRedirects publishes req with the redirects of in before the rules the
// release it is based on has.
func (s *Service) publishRedirects(ctx context.Context, actor sitesvc.Actor, req sitesvc.PublishRequest, in []PageRedirect) (*sitesvc.Published, error) {
	rules, err := rulesFor(in)
	if err != nil {
		return nil, err
	}
	rel, err := s.Sites.Store.Release(ctx, req.Site, req.Base)
	if err != nil {
		return nil, err
	}
	for _, r := range rel.Redirects {
		if !slices.ContainsFunc(rules, func(n site.Redirect) bool { return n.From == r.From }) {
			rules = append(rules, r)
		}
	}
	req.Files = []sitesvc.InputFile{{Path: site.RedirectsFile, Body: []byte(site.RenderRedirects(rules))}}
	return s.Sites.Publish(ctx, actor, req)
}

// Similar finds, for an address of an old website, the page of an environment
// with the same name, "" for none.
func (s *Service) Similar(ctx context.Context, st *site.Site, env string) (func(address string) string, error) {
	e := st.Environment(env)
	if e == nil {
		return nil, site.ErrNoEnvironment
	}
	p, err := s.pagesOf(ctx, st, *e)
	if err != nil {
		return nil, err
	}
	return p.similar(), nil
}

// similar finds the page with the same name as an address.
func (p pages) similar() func(address string) string {
	names := map[string]string{}
	for _, a := range p.addresses() {
		a = strings.TrimSuffix(a, htmlExt) // as a page is linked to
		name := similarName(a)
		if had, ok := names[name]; name != "" && (!ok || len(a) < len(had)) {
			names[name] = a
		}
	}
	return func(address string) string { return names[similarName(address)] }
}

// oldEndings are what the pages of other systems end in.
var oldEndings = []string{htmlExt, ".htm", ".php", ".asp", ".aspx", ".jsp", ".cfm"}

// similarName is the last part of an address without its ending, as websites
// spell it differently: in small letters, with - between words.
func similarName(address string) string {
	name := strings.ToLower(path.Base(path.Clean(address)))
	for _, end := range oldEndings {
		if bare, ok := strings.CutSuffix(name, end); ok {
			name = bare
			break
		}
	}
	if name == "index" || name == "default" {
		return similarName(path.Dir(path.Clean(address)))
	}
	return strings.Trim(strings.NewReplacer("_", "-", " ", "-", "%20", "-").Replace(name), slash+"-.")
}

// rulesFor is the rules that send each page to another. A page served from
// name.html answers at both /name.html and /name, so both are sent on.
func rulesFor(in []PageRedirect) ([]site.Redirect, error) {
	if len(in) == 0 || len(in) > maxListed {
		return nil, refused("redirects: from 1 to %d pages at a time", maxListed)
	}
	out := make([]site.Redirect, 0, len(in))
	for _, r := range in {
		rule := site.Redirect{From: r.Page, To: strings.TrimSpace(r.To), Status: http.StatusMovedPermanently}
		if err := site.ValidateRedirect(rule); err != nil {
			return nil, refused("the redirect of %s: %s", r.Page, err.Error())
		}
		if path.Clean(rule.From) == path.Clean(rule.To) {
			return nil, refused("the redirect of %s: it would send the page to itself", r.Page)
		}
		out = append(out, rule)
		if bare, ok := strings.CutSuffix(r.Page, htmlExt); ok && bare != path.Clean(rule.To) {
			out = append(out, site.Redirect{From: bare, To: rule.To, Status: rule.Status})
		}
	}
	return out, nil
}

// LeaveGone records that a missing page is left without a redirect, or takes
// that back.
func (s *Service) LeaveGone(ctx context.Context, actor sitesvc.Actor, ref, page string, gone bool) error {
	st, err := s.open(ctx, actor, ref)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(page, slash) || len(page) > maxPage {
		return refused("page %q: an address of the site, starting with /", page)
	}
	return refusal(s.Store.SetLeftGone(ctx, st.ID, page, gone))
}

// maxPage bounds a page's address.
const maxPage = 2000
