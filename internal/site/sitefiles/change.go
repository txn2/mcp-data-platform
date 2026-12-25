package sitefiles

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitecrawl"
	"github.com/txn2/mcp-data-platform/internal/site/siterefs"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// maxPath bounds the name of a file with its folders.
const maxPath = 1024

// MoveRequest renames or moves a file, or a folder when From ends in a slash.
type MoveRequest struct {
	From string `json:"from" example:"news/holidays.html"`
	To   string `json:"to" example:"news/christmas.html"`
	// Base is the release dev serves, which the person saw.
	Base int `json:"base" example:"19"`
	// Redirect sends the old addresses of pages to the new ones.
	Redirect bool   `json:"redirect"`
	Note     string `json:"note,omitempty"`
	// DryRun says what would change and changes nothing.
	DryRun bool `json:"dry_run,omitempty"`
}

// Moved is what a move did, or would do.
type Moved struct {
	// Release is the new release in dev, 0 for a dry run.
	Release int `json:"release,omitempty" example:"20"`
	// Files is how many files moved, and Links how many files had a link to
	// one of them changed.
	Files     int             `json:"files" example:"1"`
	Links     int             `json:"links" example:"3"`
	Redirects []site.Redirect `json:"redirects"`
}

// moving is one move being worked out.
type moving struct {
	req     MoveRequest
	w       *sitesvc.Working
	made    map[string]string // the page a file becomes, by the file
	have    map[string]bool   // what the site serves
	renamed map[string]string // moved, read once
	pub     sitesvc.PublishRequest
	out     *Moved
}

// Move renames a file, changes the links to it in the other files, and
// redirects its old address, in one release.
func (s *Service) Move(ctx context.Context, actor sitesvc.Actor, ref string, req MoveRequest) (*Moved, error) {
	w, err := s.changing(ctx, actor, ref, req.Base)
	if err != nil {
		return nil, err
	}
	m := &moving{w: w, made: map[string]string{}, have: map[string]bool{}}
	if m.req, err = checkMove(req, w); err != nil {
		return nil, err
	}
	m.know()
	texts, err := s.texts(ctx, w.Site.ID, w.Files, func(f site.File) bool { return contenttype.IsTextual(f.ContentType) })
	if err != nil {
		return nil, err
	}
	m.pub = sitesvc.PublishRequest{Site: ref, Environment: site.EnvDev, Source: "rename " + m.req.From, Note: req.Note, Base: req.Base, DryRun: req.DryRun}
	out := &Moved{Redirects: []site.Redirect{}}
	m.out = out
	for _, f := range w.Files {
		var text *string
		if t, ok := texts[f.Path]; ok {
			text = &t
		}
		if err := s.moveFile(ctx, m, f, text); err != nil {
			return nil, err
		}
	}
	rules, added := m.rules()
	out.Redirects = added
	if !slices.Equal(rules, w.Release.Redirects) {
		m.pub.Files = append(m.pub.Files, sitesvc.InputFile{Path: site.RedirectsFile, Body: []byte(site.RenderRedirects(rules))})
	}
	got, err := s.Sites.Publish(ctx, actor, m.pub)
	if err != nil {
		return nil, err
	}
	if !req.DryRun {
		out.Release = got.Release.Number
	}
	return out, nil
}

// know reads which page each file makes, and what the site has.
func (m *moving) know() {
	for out, from := range sourcesOf(m.w) {
		if path.Ext(out) == htmlExt {
			m.made[from] = out
		}
	}
	for _, f := range m.w.Output {
		m.have[f.Path] = true
	}
	m.renamed = m.moved()
}

// moveFile adds a file to the release when its place or its links change. text
// is nil for a file that is not text.
func (s *Service) moveFile(ctx context.Context, m *moving, f site.File, text *string) error {
	to := m.to(f.Path)
	var body []byte
	if text != nil {
		changed, links := m.relink(f.Path, *text)
		if links > 0 && to == f.Path {
			m.out.Links++
		}
		if to == f.Path && changed == *text {
			return nil
		}
		body = []byte(changed)
	}
	if text == nil {
		if to == f.Path {
			return nil
		}
		var err error
		if body, err = s.Sites.ReadStored(ctx, m.w.Site.ID, f); err != nil {
			return err
		}
	}
	m.pub.Files = append(m.pub.Files, sitesvc.InputFile{Path: to, Body: body})
	if to != f.Path {
		m.out.Files++
		m.pub.Remove = append(m.pub.Remove, f.Path)
	}
	return nil
}

// changing opens dev for someone who may publish to it, and refuses a change
// made from another release than base before anything else is said about it.
func (s *Service) changing(ctx context.Context, actor sitesvc.Actor, ref string, base int) (*sitesvc.Working, error) {
	w, err := s.open(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	if base != w.Env.Release {
		return nil, textpatch.StaleBaseError(base, w.Env.Release)
	}
	return w, nil
}

// open opens dev for someone who may publish to it.
func (s *Service) open(ctx context.Context, actor sitesvc.Actor, ref string) (*sitesvc.Working, error) {
	if err := s.Sites.MayPublish(ctx, actor, ref, site.EnvDev); err != nil {
		return nil, err
	}
	return s.Sites.Working(ctx, actor, site.Ref{Site: ref, Environment: site.EnvDev})
}

func refuse(format string, args ...any) error {
	return &sitesvc.RefusedError{Msg: fmt.Sprintf(format, args...)}
}

func checkMove(req MoveRequest, w *sitesvc.Working) (MoveRequest, error) {
	req, err := cleanMove(req)
	if err != nil {
		return req, err
	}
	folder, found := strings.HasSuffix(req.From, slash), false
	for _, f := range w.Files {
		if _, in := within(f.Path, req.From); in {
			found = true
			continue
		}
		if _, in := within(f.Path, req.To); !in {
			continue
		}
		if !folder {
			return req, refuse("There is already a file with the name %q. Choose another name.", req.To)
		}
		return req, refuse("There is already a folder with the name %q. Choose another name.", strings.TrimSuffix(req.To, slash))
	}
	if !found {
		return req, refuse("dev has no %q.", strings.TrimSuffix(req.From, slash))
	}
	return req, nil
}

// cleanMove is the request with both names as files are named.
func cleanMove(req MoveRequest) (MoveRequest, error) {
	folder := strings.HasSuffix(req.From, slash)
	for _, p := range []*string{&req.From, &req.To} {
		if n := utf8.RuneCountInString(*p); n > maxPath {
			return req, refuse("The name has %d characters with its folders. It can have at most %d.", n, maxPath)
		}
		clean, err := sitesvc.CleanPath(strings.Trim(*p, slash))
		if err != nil {
			return req, refuse("%s", err.Error())
		}
		if *p = clean; folder {
			*p += slash
		}
	}
	switch {
	case req.From == req.To:
		return req, refuse("The new name is the same as the old one.")
	case site.IsDataFile(req.From) || site.IsDataFile(req.To):
		return req, refuse("%q has a meaning for the site by its name, so it cannot be renamed, and no other file can get this name.", path.Base(req.From))
	case folder && strings.HasPrefix(req.To, req.From):
		return req, refuse("A folder cannot be moved into itself.")
	}
	return req, nil
}

// within is what remains of a file's path in what is named, a file or, with a
// slash at its end, a folder.
func within(name, of string) (rest string, in bool) {
	if strings.HasSuffix(of, slash) {
		return strings.CutPrefix(name, of)
	}
	return "", name == of
}

// to is where a file is after the move.
func (m *moving) to(name string) string {
	if rest, in := within(name, m.req.From); in {
		return m.req.To + rest
	}
	return name
}

// page is what a file is served as before the move, and after it.
func (m *moving) page(name string) (was, is string) {
	was, is = name, m.to(name)
	if out, ok := m.made[name]; ok {
		was = out
		if is != name {
			is = strings.TrimSuffix(is, path.Ext(is)) + path.Ext(out)
		} else {
			is = out
		}
	}
	return was, is
}

// moved is each served file that has a new name.
func (m *moving) moved() map[string]string {
	out := map[string]string{}
	for _, f := range m.w.Files {
		if was, is := m.page(f.Path); was != is {
			out[was] = is
		}
	}
	return out
}

// relink is a file's text with the addresses of what moved changed, and how
// many were. A file that moves to another folder keeps leading where it did.
func (m *moving) relink(name, text string) (changed string, links int) {
	from, now := "", ""
	if !strings.HasPrefix(name, "_") && !strings.Contains(name, "/_") {
		was, is := m.page(name)
		from, now = slash+was, slash+is
	}
	moved := m.renamed
	var b strings.Builder
	at := 0
	for _, r := range siterefs.Find(name, text) {
		address := r.Address(from)
		target := resolve(m.have, address)
		is, hit := moved[target]
		away := path.Dir(from) != path.Dir(now) && !strings.HasPrefix(r.Raw, slash)
		if address == "" || target == "" || !hit && !away {
			continue
		}
		if to := is; hit {
			address = like(address, target, to)
			links++
		}
		_, _ = b.WriteString(text[at:r.Start])
		_, _ = b.WriteString(r.Moved(now, address))
		at = r.End
	}
	_, _ = b.WriteString(text[at:])
	return b.String(), links
}

// like is the address of the file is, written as address was for the file was:
// with its whole name, or as short as a page is linked to.
func like(address, was, is string) string {
	if address == slash+was {
		return slash + is
	}
	return addressOf(is)
}

// rules are the site's redirects after the move, and those added.
func (m *moving) rules() (all, added []site.Redirect) {
	moved := m.renamed
	taken := map[string]bool{}
	for _, is := range moved {
		taken[strings.TrimSuffix(addressOf(is), slash)] = true
	}
	for _, r := range m.w.Release.Redirects {
		if taken[strings.TrimSuffix(r.From, slash)] {
			continue // the page itself answers there now
		}
		to := siterefs.Ref{Raw: r.To}
		address := to.Address("")
		target := resolve(m.have, address)
		if is, ok := moved[target]; ok {
			r.To = to.Moved("", like(address, target, is))
		}
		all = append(all, r)
	}
	added = m.added()
	return append(slices.Clone(added), all...), added
}

// added are the redirects from the old addresses, none unless asked for.
func (m *moving) added() []site.Redirect {
	added := []site.Redirect{}
	if !m.req.Redirect {
		return added
	}
	if strings.HasSuffix(m.req.From, slash) {
		if slices.ContainsFunc(m.w.Files, func(f site.File) bool {
			was, is := m.page(f.Path)
			return was != is && path.Ext(was) == htmlExt
		}) {
			added = append(added, site.Redirect{From: slash + m.req.From + "*", To: slash + m.req.To + ":splat", Status: http.StatusMovedPermanently})
		}
		return added
	}
	if was, is := m.page(m.req.From); path.Ext(was) == htmlExt {
		for _, from := range slices.Compact([]string{addressOf(was), slash + was}) {
			if from != slash {
				added = append(added, site.Redirect{From: from, To: addressOf(is), Status: http.StatusMovedPermanently})
			}
		}
	}
	return added
}

// RemoveRequest deletes a file, or a folder when Path ends in a slash.
type RemoveRequest struct {
	Path string `json:"path" example:"img/"`
	Base int    `json:"base" example:"19"`
	Note string `json:"note,omitempty"`
}

// Remove deletes what a path names, in one release of dev, and answers it.
func (s *Service) Remove(ctx context.Context, actor sitesvc.Actor, ref string, req RemoveRequest) (*sitesvc.Published, int, error) {
	w, err := s.changing(ctx, actor, ref, req.Base)
	if err != nil {
		return nil, 0, err
	}
	pub := sitesvc.PublishRequest{Site: ref, Environment: site.EnvDev, Source: "delete " + req.Path, Note: req.Note, Base: req.Base}
	name := strings.TrimPrefix(req.Path, slash)
	for _, f := range w.Files {
		if _, in := within(f.Path, name); in && name != "" {
			pub.Remove = append(pub.Remove, f.Path)
		}
	}
	if site.IsDataFile(name) {
		pub.Remove = []string{name}
	}
	if len(pub.Remove) == 0 {
		return nil, 0, refuse("dev has no %q.", strings.TrimSuffix(name, slash))
	}
	out, err := s.Sites.Publish(ctx, actor, pub)
	return out, len(pub.Remove), err
}

// Newer tells who published first, for a change refused because dev has
// another release than the one it was made from. Any other error is as it was.
func (s *Service) Newer(ctx context.Context, ref string, err error) error {
	stale, ok := errors.AsType[*textpatch.Error](err)
	if !ok || stale.Code != textpatch.CodeStaleBase {
		return err
	}
	st, ferr := s.Sites.Find(ctx, ref)
	if ferr != nil {
		return err
	}
	env := st.Environment(site.EnvDev)
	if env == nil || env.Release == 0 {
		return err
	}
	rel, rerr := s.Sites.Store.Release(ctx, st.ID, env.Release)
	if rerr != nil {
		return err
	}
	return &basedon.StaleError{By: rel.CreatedBy, At: rel.CreatedAt, Current: strconv.Itoa(env.Release)}
}

// FormsRequest replaces the forms of pages with forms of the platform.
type FormsRequest struct {
	Base int `json:"base" example:"19"`
	// Forms names the form for each page, by the page's address.
	Forms map[string]string `json:"forms" validate:"required"`
}

// ReplaceForms puts forms of the platform where copied pages have their own,
// in one release of dev (#3379).
func (s *Service) ReplaceForms(ctx context.Context, actor sitesvc.Actor, ref, portalURL string, req FormsRequest) (*sitesvc.Published, error) {
	w, err := s.changing(ctx, actor, ref, req.Base)
	if err != nil {
		return nil, err
	}
	if len(req.Forms) == 0 {
		return nil, refuse("Choose a form for at least one page.")
	}
	files, byName := map[string]bool{}, map[string]site.File{}
	for _, f := range w.Files {
		files[f.Path], byName[f.Path] = true, f
	}
	pub := sitesvc.PublishRequest{Site: ref, Environment: site.EnvDev, Source: "forms", Note: "Forms of this portal in place of the copied ones", Base: req.Base}
	for page, form := range req.Forms {
		name := resolve(files, page)
		if name == "" {
			return nil, refuse("dev has no page %q.", page)
		}
		if !sitecrawl.FormName(form) {
			return nil, refuse("There is no form %q.", form)
		}
		body, err := s.Sites.ReadStored(ctx, w.Site.ID, byName[name])
		if err != nil {
			return nil, err
		}
		changed, n := sitecrawl.ReplaceForms(body, portalURL, form)
		if n == 0 {
			return nil, refuse("The page %q has no form any more.", page)
		}
		pub.Files = append(pub.Files, sitesvc.InputFile{Path: name, Body: changed})
	}
	return s.Sites.Publish(ctx, actor, pub)
}
