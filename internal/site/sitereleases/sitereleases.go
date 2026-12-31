// Package sitereleases is what the pages about a site's releases say (#3384,
// #3391, #3392): the list with who made each and when its files will be
// deleted, the releases an environment can go back to, what one changed, and
// where a file went.
package sitereleases

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// Store is what of the sites' store this reads.
type Store interface {
	Releases(ctx context.Context, siteID string) ([]site.Release, error)
	Release(ctx context.Context, siteID string, number int) (*site.Release, error)
	KeptBy(ctx context.Context, siteID string) (map[int][]string, error)
	Tree(ctx context.Context, releaseID, tree string) ([]site.File, error)
}

// Service reads releases.
type Service struct {
	DB    *sql.DB
	Store Store
	// Default is the release an environment goes back to when none is named.
	Default func(ctx context.Context, st *site.Site, env *site.Environment) (int, error)
	// NextSweep is when the files of releases past every limit are deleted
	// next, zero when they are not.
	NextSweep func(ctx context.Context) (time.Time, error)
	// Names are people's names, for a search.
	Names func(ctx context.Context, emails []string) (map[string]string, error)
}

// Reader is what the person asking may know.
type Reader struct {
	Manage bool
	// Open are the environments they can open.
	Open []string
}

func (r Reader) sees(env string) bool { return slices.Contains(r.Open, env) }

// Origin is where a release came from when it was not published by hand.
type Origin struct {
	Kind string `json:"kind" enums:"website,branch,site" example:"branch"`
	// Name is the website copied, the branch, or the site it was copied from.
	Name string `json:"name" example:"store-finder-search"`
	// Release is the release of the branch.
	Release int `json:"release,omitempty" example:"3"`
}

// Leaving is when and why a release's files will be deleted.
type Leaving struct {
	At time.Time `json:"at"`
	// Environment kept it last, and keeps only its last Keeps releases; absent
	// where the reader may not know of it.
	Environment string `json:"environment,omitempty" example:"prod"`
	Keeps       int    `json:"keeps,omitempty" example:"50"`
}

// Release is a line of the list.
type Release struct {
	Number    int       `json:"number" example:"19"`
	Note      string    `json:"note"`
	CreatedBy string    `json:"created_by" example:"jane@example.com"`
	CreatedAt time.Time `json:"created_at"`
	// ByAgent is one an assistant made for CreatedBy.
	ByAgent bool                 `json:"by_agent,omitempty"`
	Changes *site.ReleaseChanges `json:"changes,omitempty"`
	Files   int                  `json:"files" example:"48"`
	Bytes   int64                `json:"bytes" example:"184320"`
	Base    int                  `json:"base,omitempty" example:"18"`
	Origin  *Origin              `json:"origin,omitempty"`
	// ServedIn are the environments serving it now, and KeptBy what keeps it.
	ServedIn []string `json:"served_in" example:"dev"`
	KeptBy   []string `json:"kept_by" example:"dev,prod"`
	// Deleted is when its files were deleted, and Leaving when they will be.
	Deleted *time.Time `json:"deleted,omitempty"`
	Leaving *Leaving   `json:"leaving,omitempty"`
	// Pictures are the environments a picture of its start page is of.
	Pictures []string `json:"pictures" example:"dev"`
	// Match is the first file of the release whose name has the words searched
	// for, for the people who manage the site.
	Match string `json:"match,omitempty" example:"news/summer-sale.html"`

	servedOnce []string
}

// List is a page of releases.
type List struct {
	// Online are the releases environments serve now, the newest first.
	Online []Release `json:"online"`
	Items  []Release `json:"items"`
	listquery.Counts
}

func releaseQuery(names map[string]string) listquery.Memory[Release] {
	return listquery.Memory[Release]{
		Text: func(r Release) []string {
			return []string{r.Note, "release " + strconv.Itoa(r.Number), r.Match}
		},
		Owners: func(r Release) []listquery.Owner {
			return []listquery.Owner{{Address: r.CreatedBy, Name: names[strings.ToLower(r.CreatedBy)]}}
		},
		Filters: map[string]func(Release) []string{
			"environment": func(r Release) []string { return r.servedOnce },
			"person":      func(r Release) []string { return []string{strings.ToLower(r.CreatedBy)} },
			"state":       func(r Release) []string { return []string{r.state()} },
		},
		Sorts:   map[string]func(a, b Release) int{"number": func(a, b Release) int { return cmp.Compare(a.Number, b.Number) }},
		Default: func(a, b Release) int { return cmp.Compare(b.Number, a.Number) },
		Labels:  map[string]func(string) string{"person": func(v string) string { return names[v] }},
	}
}

// Fields are what the list can be asked for.
func Fields() listquery.Fields { return releaseQuery(nil).Fields() }

// state is kept, leaving or deleted.
func (r Release) state() string {
	switch {
	case r.Deleted != nil:
		return "deleted"
	case r.Leaving != nil:
		return "leaving"
	}
	return "kept"
}

// List is a page of a site's releases.
func (s *Service) List(ctx context.Context, st *site.Site, who Reader, req listquery.Request) (*List, error) {
	all, err := s.all(ctx, st, who)
	if err != nil {
		return nil, err
	}
	list, err := s.asked(ctx, st, who, all, req)
	if err != nil {
		return nil, err
	}
	out := &List{Online: []Release{}}
	for i := range all {
		if len(all[i].ServedIn) > 0 {
			out.Online = append(out.Online, all[i])
		}
	}
	out.Items, out.Counts = list.Of(all, req)
	return out, nil
}

// asked is the list as a request searches it, with the file that matched set in
// all. The names of files are searched for the people who manage the site, who
// alone can read them.
func (s *Service) asked(ctx context.Context, st *site.Site, who Reader, all []Release, req listquery.Request) (listquery.Memory[Release], error) {
	emails := make([]string, 0, len(all))
	for i := range all {
		emails = append(emails, all[i].CreatedBy)
	}
	names, err := s.Names(ctx, emails)
	if err != nil {
		return listquery.Memory[Release]{}, fmt.Errorf("reading names: %w", err)
	}
	if req.Query != "" && who.Manage {
		files, err := s.matching(ctx, st.ID, req.Query)
		if err != nil {
			return listquery.Memory[Release]{}, err
		}
		for i := range all {
			all[i].Match = files[all[i].Number]
		}
	}
	return releaseQuery(names), nil
}

// matching is the first file each release of a site wrote whose name has text,
// ignoring case.
func (s *Service) matching(ctx context.Context, siteID, text string) (map[int]string, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT r.number, MIN(f.path) FROM site_releases r
		  JOIN site_release_files f ON f.release_id = r.id AND f.tree = 'output'
		 WHERE r.site_id = $1 AND strpos(lower(f.path), lower($2)) > 0
		 GROUP BY r.number`, siteID, text)
	if err != nil {
		return nil, fmt.Errorf("searching the files of releases: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[int]string{}
	for rows.Next() {
		var n int
		var path string
		if err := rows.Scan(&n, &path); err != nil {
			return nil, fmt.Errorf("searching the files of releases: %w", err)
		}
		out[n] = path
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("searching the files of releases: %w", err)
	}
	return out, nil
}

// One is a release as the list has it, and where it stands in the list.
type One struct {
	Release
	Place listquery.Place `json:"place"`
}

// One is one release. Its place is in the list the request asks for.
func (s *Service) One(ctx context.Context, st *site.Site, who Reader, number int, req listquery.Request) (*One, error) {
	all, err := s.all(ctx, st, who)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(all, func(r Release) bool { return r.Number == number })
	if i < 0 {
		return nil, site.ErrNoRelease
	}
	list, err := s.asked(ctx, st, who, all, req)
	if err != nil {
		return nil, err
	}
	out, ids := &One{Release: all[i]}, []string{}
	req.Page, req.PerPage = 1, len(all)
	found, _ := list.Of(all, req)
	for _, r := range found {
		ids = append(ids, strconv.Itoa(r.Number))
	}
	out.Place = listquery.PlaceOf(ids, strconv.Itoa(number))
	return out, nil
}

// moved is what the moves of environments say of the releases.
type moved struct {
	byAgent map[int]bool
	// in are the environments that served each, and last the one that took it
	// up last.
	in   map[int][]string
	last map[int]string
}

func (s *Service) all(ctx context.Context, st *site.Site, who Reader) ([]Release, error) {
	var (
		rels  []site.Release
		kept  map[int][]string
		moves *moved
		pics  map[int][]string
		next  time.Time
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { rels, err = s.Store.Releases(gctx, st.ID); return err })
	g.Go(func() (err error) { kept, err = s.Store.KeptBy(gctx, st.ID); return err })
	g.Go(func() (err error) { moves, err = s.moves(gctx, st.ID); return err })
	g.Go(func() (err error) { pics, err = s.pictures(gctx, st.ID); return err })
	g.Go(func() (err error) { next, err = s.NextSweep(gctx); return err })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the releases of a site: %w", err)
	}
	seen := func(envs []string) []string {
		out := []string{}
		for _, e := range envs {
			if who.Manage || who.sees(e) {
				out = append(out, e)
			}
		}
		return out
	}
	out := make([]Release, 0, len(rels))
	for i := range rels {
		r := &rels[i]
		v := Release{
			Number: r.Number, Note: r.Note, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, ByAgent: moves.byAgent[r.Number], Changes: r.Changes,
			Files: r.FileCount, Bytes: r.TotalBytes, Base: r.Base, ServedIn: seen(site.ServedBy(st, r.Number)), KeptBy: []string{}, Deleted: r.PrunedAt,
			Pictures: seen(pics[r.Number]), servedOnce: seen(moves.in[r.Number]),
		}
		if who.Manage {
			v.Origin = originOf(r.Source)
		}
		switch {
		case r.PrunedAt != nil:
		case len(kept[r.Number]) > 0:
			v.KeptBy = seen(kept[r.Number])
		case !next.IsZero():
			v.Leaving = leaving(st, who, moves.last[r.Number], next)
		}
		out = append(out, v)
	}
	return out, nil
}

func leaving(st *site.Site, who Reader, env string, at time.Time) *Leaving {
	out := &Leaving{At: at}
	e := st.Environment(env)
	if e == nil || !who.Manage && !who.sees(env) {
		return out
	}
	out.Environment, out.Keeps = env, e.Keep
	return out
}

// originOf reads what a publish wrote about where its files came from.
func originOf(source string) *Origin {
	kind, rest, _ := strings.Cut(source, " ")
	switch kind {
	case "crawl":
		return &Origin{Kind: "website", Name: rest}
	case "branch":
		name, n, _ := strings.Cut(rest, " release ")
		number, _ := strconv.Atoi(n)
		return &Origin{Kind: "branch", Name: name, Release: number}
	case "copy":
		if name, ok := strings.CutPrefix(rest, "from "); ok {
			return &Origin{Kind: "site", Name: name}
		}
	}
	return nil
}

func (s *Service) moves(ctx context.Context, siteID string) (*moved, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT to_release, environment, bool_or(by_agent AND action IN ('publish', 'branch')), MAX(id) AS last
		  FROM site_deployments WHERE site_id = $1 AND to_release > 0 AND to_release <> from_release AND removed_at IS NULL
		 GROUP BY to_release, environment ORDER BY last`, siteID)
	if err != nil {
		return nil, fmt.Errorf("reading the moves of releases: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := &moved{byAgent: map[int]bool{}, in: map[int][]string{}, last: map[int]string{}}
	for rows.Next() {
		var n int
		var env string
		var agent bool
		if err := rows.Scan(&n, &env, &agent, new(int64)); err != nil {
			return nil, fmt.Errorf("reading the moves of releases: %w", err)
		}
		out.byAgent[n] = out.byAgent[n] || agent
		out.in[n] = append(out.in[n], env)
		out.last[n] = env
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the moves of releases: %w", err)
	}
	return out, nil
}

func (s *Service) pictures(ctx context.Context, siteID string) (map[int][]string, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT release_number, array_agg(environment ORDER BY drawn_at DESC) FROM site_release_pictures WHERE site_id = $1 GROUP BY release_number`, siteID)
	if err != nil {
		return nil, fmt.Errorf("reading the pictures of releases: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[int][]string{}
	for rows.Next() {
		var n int
		var envs pq.StringArray
		if err := rows.Scan(&n, &envs); err != nil {
			return nil, fmt.Errorf("reading the pictures of releases: %w", err)
		}
		out[n] = envs
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the pictures of releases: %w", err)
	}
	return out, nil
}

// PictureKey is where the picture of a release in an environment is stored, ""
// for none.
func (s *Service) PictureKey(ctx context.Context, siteID string, number int, env string) (string, error) {
	var keys pq.StringArray
	err := s.DB.QueryRowContext(ctx, `
		SELECT ARRAY(SELECT tile_key FROM site_release_pictures WHERE site_id = $1 AND release_number = $2 AND environment = $3)`,
		siteID, number, env).Scan(&keys)
	if err != nil {
		return "", fmt.Errorf("reading the picture of a release: %w", err)
	}
	if len(keys) == 0 {
		return "", nil
	}
	return keys[0], nil
}

// Earlier is a release an environment can go back to.
type Earlier struct {
	Release
	// ServedAt is when the environment last took it up.
	ServedAt time.Time `json:"served_at"`
	// FilesBack is how many files change back.
	FilesBack int `json:"files_back" example:"4"`
	// Default is the one chosen when none is.
	Default bool `json:"default,omitempty"`
}

// EarlierList are the releases an environment can go back to, the one it
// served last first.
type EarlierList struct {
	Items []Earlier `json:"items"`
	Total int       `json:"total" example:"12"`
	// Deleted is how many more it served whose files were deleted.
	Deleted int `json:"deleted" example:"3"`
	// Keeps is how many releases the environment keeps, 0 for all.
	Keeps int `json:"keeps" example:"50"`
}

// parallel is how many releases are compared at once.
const parallel = 4

// Earlier reads the releases env can go back to, for someone who manages the
// site.
func (s *Service) Earlier(ctx context.Context, st *site.Site, env *site.Environment, offset, limit int) (*EarlierList, error) {
	all, err := s.all(ctx, st, Reader{Manage: true})
	if err != nil {
		return nil, err
	}
	by := map[int]*Release{}
	for i := range all {
		by[all[i].Number] = &all[i]
	}
	served, err := s.served(ctx, st.ID, env.Name)
	if err != nil {
		return nil, err
	}
	out := &EarlierList{Items: []Earlier{}, Keeps: env.Keep}
	can := []Earlier{}
	for _, m := range served {
		r := by[m.number]
		switch {
		case r == nil || m.number == env.Release:
		case r.Deleted != nil:
			out.Deleted++
		default:
			can = append(can, Earlier{Release: *r, ServedAt: m.at})
		}
	}
	out.Total = len(can)
	if len(can) == 0 {
		return out, nil
	}
	// With no older one, the choice is the person's.
	first, _ := s.Default(ctx, st, env)
	out.Items = can[min(offset, len(can)):min(offset+limit, len(can))]
	return out, s.filesBack(ctx, st, env, first, out.Items)
}

func (s *Service) filesBack(ctx context.Context, st *site.Site, env *site.Environment, first int, items []Earlier) error {
	now, err := s.filesOf(ctx, st, env.Release)
	if err != nil {
		return err
	}
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(parallel)
	for i := range items {
		items[i].Default = items[i].Number == first
		g.Go(func() error {
			then, err := s.filesOf(gctx, st, items[i].Number)
			if err != nil {
				return err
			}
			items[i].FilesBack = len(differences(now, then))
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return fmt.Errorf("comparing earlier releases: %w", err)
	}
	return nil
}

type move struct {
	number int
	at     time.Time
}

func (s *Service) served(ctx context.Context, siteID, env string) ([]move, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT to_release, MAX(created_at), MAX(id) AS last FROM site_deployments
		 WHERE site_id = $1 AND environment = $2 AND removed_at IS NULL AND to_release > 0 AND to_release <> from_release
		 GROUP BY to_release ORDER BY last DESC`, siteID, env)
	if err != nil {
		return nil, fmt.Errorf("reading what an environment served: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []move
	for rows.Next() {
		var m move
		if err := rows.Scan(&m.number, &m.at, new(int64)); err != nil {
			return nil, fmt.Errorf("reading what an environment served: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading what an environment served: %w", err)
	}
	return out, nil
}

func (s *Service) filesOf(ctx context.Context, st *site.Site, number int) (map[string]site.File, error) {
	if number == 0 {
		return map[string]site.File{}, nil
	}
	rel, err := s.Store.Release(ctx, st.ID, number)
	if err != nil {
		return nil, err
	}
	if rel.Pruned {
		return nil, &sitesvc.RefusedError{Msg: fmt.Sprintf("Release %d cannot be compared because its files have been deleted.", number)}
	}
	list, err := s.Store.Tree(ctx, rel.ID, site.TreeOutput)
	if err != nil {
		return nil, err
	}
	out := make(map[string]site.File, len(list))
	for i := range list {
		out[list[i].Path] = list[i]
	}
	return out, nil
}

// The ways a file differs between two releases.
const (
	Added   = "added"
	Changed = "changed"
	Deleted = "deleted"
)

// Change is a file that is different in two releases.
type Change struct {
	Path   string `json:"path" example:"index.html"`
	Change string `json:"change" enums:"added,changed,deleted" example:"changed"`
	// ContentType and Size are the later file's, or those of the deleted one.
	ContentType string `json:"content_type" example:"text/html"`
	Size        int64  `json:"size" example:"4096"`
	// SizeBefore is the earlier file's.
	SizeBefore int64 `json:"size_before,omitempty" example:"3980"`
}

func differences(from, to map[string]site.File) []Change {
	out := []Change{}
	for path, f := range to {
		was, had := from[path]
		c := Change{Path: path, Change: Added, ContentType: f.ContentType, Size: f.Size, SizeBefore: was.Size}
		switch {
		case had && was.SHA256 == f.SHA256 && was.ContentType == f.ContentType:
			continue
		case had:
			c.Change = Changed
		}
		out = append(out, c)
	}
	for path, f := range from {
		if _, is := to[path]; !is {
			out = append(out, Change{Path: path, Change: Deleted, ContentType: f.ContentType, Size: f.Size})
		}
	}
	return out
}

func changeQuery() listquery.Memory[Change] {
	return listquery.Memory[Change]{
		Text:    func(c Change) []string { return []string{c.Path} },
		Name:    func(c Change) []string { return []string{c.Path} },
		Filters: map[string]func(Change) []string{"change": func(c Change) []string { return []string{c.Change} }},
		Sorts:   map[string]func(a, b Change) int{"path": func(a, b Change) int { return cmp.Compare(a.Path, b.Path) }},
		Default: func(a, b Change) int { return cmp.Compare(a.Path, b.Path) },
	}
}

// ChangeFields are what the list of changes can be asked for.
func ChangeFields() listquery.Fields { return changeQuery().Fields() }

// Changes is a page of what is different.
type Changes struct {
	From int `json:"from" example:"18"`
	To   int `json:"to" example:"19"`
	// RedirectsAdded and RedirectsRemoved are how many redirects differ.
	RedirectsAdded   int      `json:"redirects_added" example:"0"`
	RedirectsRemoved int      `json:"redirects_removed" example:"0"`
	Items            []Change `json:"items"`
	listquery.Counts
}

// Changes compares two releases, from 0 for nothing.
func (s *Service) Changes(ctx context.Context, st *site.Site, from, to int, req listquery.Request) (*Changes, error) {
	var a, b map[string]site.File
	var was, is []site.Redirect
	g, gctx := errgroup.WithContext(ctx)
	read := func(n int, files *map[string]site.File, redirects *[]site.Redirect) {
		g.Go(func() (err error) { *files, err = s.filesOf(gctx, st, n); return err })
		if n != 0 {
			g.Go(func() error {
				rel, err := s.Store.Release(gctx, st.ID, n)
				if err == nil {
					*redirects = rel.Redirects
				}
				return err
			})
		}
	}
	read(from, &a, &was)
	read(to, &b, &is)
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("comparing two releases: %w", err)
	}
	out := &Changes{From: from, To: to, RedirectsAdded: len(site.MissingRedirects(is, was)), RedirectsRemoved: len(site.MissingRedirects(was, is))}
	out.Items, out.Counts = changeQuery().Of(differences(a, b), req)
	return out, nil
}

func fileQuery() listquery.Memory[site.File] {
	return listquery.Memory[site.File]{
		Text: func(f site.File) []string { return []string{f.Path} },
		Name: func(f site.File) []string { return []string{f.Path} },
		Sorts: map[string]func(a, b site.File) int{
			"path": func(a, b site.File) int { return cmp.Compare(a.Path, b.Path) },
			"size": func(a, b site.File) int { return cmp.Compare(a.Size, b.Size) },
		},
		Default: func(a, b site.File) int { return cmp.Compare(a.Path, b.Path) },
	}
}

func redirectQuery() listquery.Memory[site.Redirect] {
	return listquery.Memory[site.Redirect]{
		Text: func(r site.Redirect) []string {
			from, to := r.From, r.To
			return []string{from, to}
		},
		Default: func(site.Redirect, site.Redirect) int { return 0 }, // the order they are read in
	}
}

// FileFields and RedirectFields are what those lists can be asked for.
func FileFields() listquery.Fields { return fileQuery().Fields() }

// RedirectFields is FileFields for a release's redirects.
func RedirectFields() listquery.Fields { return redirectQuery().Fields() }

// Files is a page of a release's files.
type Files struct {
	Items []site.File `json:"items"`
	listquery.Counts
}

// Files reads a page of a release's files.
func (s *Service) Files(ctx context.Context, st *site.Site, number int, req listquery.Request) (*Files, error) {
	files, err := s.filesOf(ctx, st, number)
	if err != nil {
		return nil, err
	}
	out := &Files{}
	out.Items, out.Counts = fileQuery().Of(slices.Collect(maps.Values(files)), req)
	return out, nil
}

// Redirects is a page of a release's redirects.
type Redirects struct {
	Items []site.Redirect `json:"items"`
	listquery.Counts
}

// Redirects reads a page of a release's redirects.
func (s *Service) Redirects(ctx context.Context, st *site.Site, number int, req listquery.Request) (*Redirects, error) {
	rel, err := s.Store.Release(ctx, st.ID, number)
	if err != nil {
		return nil, err
	}
	out := &Redirects{}
	out.Items, out.Counts = redirectQuery().Of(rel.Redirects, req)
	return out, nil
}

// Gone is where a file that a release does not have was last.
type Gone struct {
	Path string `json:"path" example:"old/index.html"`
	// LastIn is the last release before that has it, 0 for none that is kept,
	// and DeletedIn the one after it, with who made it and when.
	LastIn    int        `json:"last_in" example:"14"`
	DeletedIn int        `json:"deleted_in,omitempty" example:"15"`
	DeletedBy string     `json:"deleted_by,omitempty"`
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
}

// Gone finds when a file left the site, looking back from a release.
func (s *Service) Gone(ctx context.Context, st *site.Site, number int, path string) (*Gone, error) {
	rels, err := s.Store.Releases(ctx, st.ID)
	if err != nil {
		return nil, err
	}
	has, err := s.wrote(ctx, st.ID, path)
	if err != nil {
		return nil, err
	}
	byID := map[string]*site.Release{}
	for i := range rels {
		byID[rels[i].ID] = &rels[i]
	}
	holds := func(r *site.Release) bool {
		for ; r != nil; r = byID[r.ManifestParent] {
			if there, wrote := has[r.ID]; wrote {
				return there
			}
		}
		return false
	}
	return lastWith(rels, number, path, holds), nil
}

// lastWith looks from a release back through rels, the newest first, for one
// that holds the file.
func lastWith(rels []site.Release, number int, path string, holds func(*site.Release) bool) *Gone {
	out := &Gone{Path: path}
	var after *site.Release
	for i := range rels {
		r := &rels[i]
		if r.Number > number {
			continue
		}
		if r.Pruned || !holds(r) {
			after = r
			continue
		}
		out.LastIn = r.Number
		if after != nil {
			out.DeletedIn, out.DeletedBy, out.DeletedAt = after.Number, after.CreatedBy, &after.CreatedAt
		}
		break
	}
	return out
}

// wrote is whether each release that says anything of a path has it.
func (s *Service) wrote(ctx context.Context, siteID, path string) (map[string]bool, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT f.release_id, NOT f.removed FROM site_release_files f JOIN site_releases r ON r.id = f.release_id
		 WHERE r.site_id = $1 AND f.path = $2 AND f.tree = $3`, siteID, path, site.TreeOutput)
	if err != nil {
		return nil, fmt.Errorf("reading the releases of a file: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		var there bool
		if err := rows.Scan(&id, &there); err != nil {
			return nil, fmt.Errorf("reading the releases of a file: %w", err)
		}
		out[id] = there
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the releases of a file: %w", err)
	}
	return out, nil
}
