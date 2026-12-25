// Package sitefiles is what the pages about a site's files do (#3388, #3389,
// #3390): the files of one folder, a search in their text, the pages that use
// a file, and moving, removing or trying a file.
package sitefiles

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siterefs"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

const (
	// parallel is how many files are read at once, and maxText the largest
	// that is looked through.
	parallel = 16
	maxText  = 2 << 20
	// maxHeld is how many sites' references are held.
	maxHeld = 4

	htmlExt   = ".html"
	cssExt    = ".css"
	indexFile = "index.html"
	slash     = "/"
)

// Service reads and changes the files of sites.
type Service struct {
	Sites *sitesvc.Service
	DB    *sql.DB

	mu   sync.Mutex
	held []*graph
}

// graph is the addresses that the pages and styles of what an environment
// serves name. Reading them costs every page, so the last few are held.
type graph struct {
	key   string
	addrs []string
	// refs are the addresses each file names, by their place in addrs.
	refs map[string][]int
	// titles are what the pages are called.
	titles map[string]string
}

func (s *Service) graphOf(ctx context.Context, w *sitesvc.Working) (*graph, error) {
	key := w.Site.ID + sitesvc.Digest(w.Output)
	if g := s.known(key); g != nil {
		return g, nil
	}
	texts, err := s.texts(ctx, w.Site.ID, w.Output, func(f site.File) bool {
		ext := strings.ToLower(path.Ext(f.Path))
		return ext == htmlExt || ext == cssExt
	})
	if err != nil {
		return nil, err
	}
	g, ids := &graph{key: key, refs: map[string][]int{}, titles: map[string]string{}}, map[string]int{}
	for name, text := range texts {
		if title := titleOf(name, text); title != "" {
			g.titles[name] = title
		}
		for _, r := range siterefs.Find(name, text) {
			to := r.Address(slash + name)
			if to == "" {
				continue
			}
			id, ok := ids[to]
			if !ok {
				id = len(g.addrs)
				ids[to], g.addrs = id, append(g.addrs, to)
			}
			g.refs[name] = append(g.refs[name], id)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.held = append(s.held, g)
	if len(s.held) > maxHeld {
		s.held = slices.Delete(s.held, 0, 1)
	}
	return g, nil
}

func (s *Service) known(key string) *graph {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, g := range s.held {
		if g.key == key {
			return g
		}
	}
	return nil
}

// texts reads the wanted files of a release.
func (s *Service) texts(ctx context.Context, siteID string, files []site.File, want func(site.File) bool) (map[string]string, error) {
	out := map[string]string{}
	var mu sync.Mutex
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(parallel)
	for _, f := range files {
		if f.Size > maxText || !want(f) {
			continue
		}
		g.Go(func() error {
			body, err := s.Sites.ReadStored(gctx, siteID, f)
			if err != nil {
				return err
			}
			mu.Lock()
			defer mu.Unlock()
			out[f.Path] = string(body)
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the files of a site: %w", err)
	}
	return out, nil
}

// users are the pages that name an address wanted says yes to, themselves or
// through a style.
func (g *graph) users(files map[string]bool, wanted func(address string) bool) map[string]bool {
	pages, styles := map[string]bool{}, []string{}
	for {
		hit := g.hits(wanted)
		found := 0
		for name, refs := range g.refs {
			switch {
			case pages[name] || slices.Contains(styles, name) || !slices.ContainsFunc(refs, func(id int) bool { return hit[id] }):
			case strings.EqualFold(path.Ext(name), cssExt):
				styles = append(styles, name)
				found++
			default:
				pages[name] = true
			}
		}
		if found == 0 {
			return pages
		}
		more := styles[len(styles)-found:]
		wanted = func(address string) bool { return slices.Contains(more, resolve(files, address)) }
	}
}

// hits are the addresses wanted says yes to, by their number.
func (g *graph) hits(wanted func(address string) bool) map[int]bool {
	hit := make(map[int]bool, len(g.addrs))
	for i, a := range g.addrs {
		if wanted(a) {
			hit[i] = true
		}
	}
	return hit
}

// resolve is the file an address of the site answers with, "" for none.
func resolve(files map[string]bool, address string) string {
	name := strings.TrimPrefix(address, slash)
	for _, c := range []string{name, strings.TrimSuffix(name, slash) + slash + indexFile, name + htmlExt} {
		c = strings.TrimPrefix(c, slash)
		if files[c] {
			return c
		}
	}
	return ""
}

// Page is a page of the site.
type Page struct {
	Path    string `json:"path" example:"news/holidays.html"`
	Address string `json:"address" example:"/news/holidays"`
	// Title is what the page calls itself.
	Title string `json:"title,omitempty" example:"Opening hours of the holidays"`
}

// addressOf is the shortest address a file answers at.
func addressOf(name string) string {
	if dir, ok := strings.CutSuffix(name, indexFile); ok && (dir == "" || strings.HasSuffix(dir, slash)) {
		return slash + dir
	}
	return slash + strings.TrimSuffix(name, htmlExt)
}

// Uses are the pages that use a file or the files of a folder.
type Uses struct {
	Pages []Page `json:"pages"`
	// Total is how many there are; Pages names the first of them.
	Total int `json:"total" example:"6"`
}

// maxPages is how many pages an answer names.
const maxPages = 50

// Uses finds the pages of an environment that use a file, or for a path that
// ends in a slash, a file of that folder: they link to it, show it, or are
// made with it. A folder of Resources is a path like any other.
func (s *Service) Uses(ctx context.Context, actor sitesvc.Actor, ref site.Ref) (*Uses, error) {
	w, err := s.Sites.Working(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	g, err := s.graphOf(ctx, w)
	if err != nil {
		return nil, err
	}
	return firstOf(g, g.using(w, ref.Path)), nil
}

func firstOf(g *graph, pages []string) *Uses {
	out := &Uses{Pages: []Page{}, Total: len(pages)}
	for _, p := range pages[:min(len(pages), maxPages)] {
		out.Pages = append(out.Pages, Page{Path: p, Address: addressOf(p), Title: g.titles[p]})
	}
	return out
}

// sourcesOf is the file each page is made from, for a site that makes pages.
func sourcesOf(w *sitesvc.Working) map[string]string {
	out := map[string]string{}
	if w.Index != nil {
		for _, e := range w.Index.Entries {
			out[e.Output] = e.Source
		}
	}
	return out
}

// covers reports whether a name is a file, or a folder that has it: "" is the
// whole site.
func covers(name, file string) bool {
	if name == "" || strings.HasSuffix(name, slash) {
		return file != "" && strings.HasPrefix(file, name)
	}
	return file == name
}

// becomes is what the files a name covers become: files of the site, and the
// pages that are made with them.
func becomes(w *sitesvc.Working, name string) (made, pages map[string]bool) {
	made, pages = map[string]bool{}, map[string]bool{}
	in := func(p string) bool { return covers(name, p) }
	from := sourcesOf(w)
	for _, f := range w.Output {
		if in(f.Path) || in(from[f.Path]) {
			made[f.Path] = true
		}
	}
	var sources []string
	for _, f := range w.Files {
		if in(f.Path) {
			sources = append(sources, f.Path)
		}
	}
	for _, out := range w.Index.Readers(sources) {
		if made[out] {
			continue
		}
		into := made
		if strings.EqualFold(path.Ext(out), htmlExt) {
			into = pages
		}
		into[out] = true
	}
	return made, pages
}

// using are the pages that use what a name covers, the ones nearest the top
// first.
func (g *graph) using(w *sitesvc.Working, name string) []string {
	name = strings.TrimPrefix(name, slash)
	files := make(map[string]bool, len(w.Output))
	for _, f := range w.Output {
		files[f.Path] = true
	}
	made, found := becomes(w, name)
	for p := range g.users(files, func(address string) bool {
		if strings.HasSuffix(name, slash) && strings.HasPrefix(address, slash+name) {
			return true
		}
		return made[resolve(files, address)]
	}) {
		found[p] = true
	}
	out := []string{}
	for p := range found {
		if !made[p] {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, nearer)
	return out
}

func nearer(a, b string) int {
	return cmp.Or(cmp.Compare(strings.Count(a, slash), strings.Count(b, slash)), strings.Compare(a, b))
}
