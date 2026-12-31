package sitefiles

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitepatch"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetree"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// Sub is a folder in a folder.
type Sub struct {
	Name string `json:"name" example:"img"`
	Path string `json:"path" example:"img/"`
	// Files is how many files it has, those in its own folders included.
	Files int `json:"files" example:"5"`
}

// File is a file of a folder.
type File struct {
	site.File
	Name string `json:"name" example:"logo.svg"`
	// ChangedAt, ChangedBy and ChangedIn are the last release that changed the
	// file. Before is true when the release before that one was deleted, so
	// the file may have been changed earlier.
	ChangedAt *time.Time `json:"changed_at,omitempty"`
	ChangedBy string     `json:"changed_by,omitempty" example:"jane@example.com"`
	ChangedIn int        `json:"changed_in,omitempty" example:"19"`
	Before    bool       `json:"before,omitempty"`
}

// Folder is a page of what a folder holds.
type Folder struct {
	Environment string `json:"environment" example:"dev"`
	Release     int    `json:"release" example:"19"`
	Path        string `json:"path" example:"img/"`
	// CanChange is whether the reader may change files here.
	CanChange bool `json:"can_change"`
	// Folders are all of them, on every page.
	Folders []Sub  `json:"folders"`
	Items   []File `json:"items"`
	listquery.Counts
}

func fileList() listquery.Memory[File] {
	byName := func(a, b File) int { return cmp.Compare(a.Path, b.Path) }
	return listquery.Memory[File]{
		Text: func(f File) []string { return []string{f.Name} },
		Name: func(f File) []string { return []string{f.Name} },
		Sorts: map[string]func(a, b File) int{
			"name":    byName,
			"size":    func(a, b File) int { return cmp.Compare(a.Size, b.Size) },
			"kind":    func(a, b File) int { return cmp.Compare(a.ContentType, b.ContentType) },
			"changed": func(a, b File) int { return cmp.Compare(a.ChangedIn, b.ChangedIn) },
		},
		Default: byName,
	}
}

// Fields are what a folder can be asked for.
func Fields() listquery.Fields { return fileList().Fields() }

// Folder reads the files directly in the folder a reference names, "" for the
// top.
func (s *Service) Folder(ctx context.Context, actor sitesvc.Actor, ref site.Ref, req listquery.Request) (*Folder, error) {
	w, err := s.Sites.Working(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	at := strings.TrimPrefix(ref.Path, slash)
	if at != "" && !strings.HasSuffix(at, slash) {
		at += slash
	}
	out := &Folder{Environment: w.Env.Name, Release: w.Release.Number, Path: at, CanChange: w.Manages && w.Env.Name == site.EnvDev}
	var files []File
	files, out.Folders = in(sitetree.Files(w.Release, w.Files, at), at)
	if len(files) == 0 && len(out.Folders) == 0 && at != "" {
		return nil, &sitesvc.RefusedError{Msg: fmt.Sprintf("There is no folder %q in %s.", strings.TrimSuffix(at, slash), w.Env.Name)}
	}
	// The order by date needs every file's; otherwise the page's own do.
	if req.Sort == "changed" {
		if err := s.dates(ctx, w, files); err != nil {
			return nil, err
		}
		out.Items, out.Counts = fileList().Of(files, req)
		return out, nil
	}
	out.Items, out.Counts = fileList().Of(files, req)
	return out, s.dates(ctx, w, out.Items)
}

// in are the files directly in a folder, and the folders in it.
func in(all []site.File, at string) ([]File, []Sub) {
	files, count := []File{}, map[string]int{}
	for _, f := range all {
		rest := strings.TrimPrefix(f.Path, at)
		if dir, _, deeper := strings.Cut(rest, slash); deeper {
			count[dir]++
			continue
		}
		files = append(files, File{File: f, Name: rest})
	}
	subs := make([]Sub, 0, len(count))
	for name, n := range count {
		subs = append(subs, Sub{Name: name, Path: at + name + slash, Files: n})
	}
	slices.SortFunc(subs, func(a, b Sub) int { return cmp.Compare(a.Name, b.Name) })
	return files, subs
}

// dates fills in the last change of each file.
func (s *Service) dates(ctx context.Context, w *sitesvc.Working, files []File) error {
	at, paths := map[string]*File{}, make([]string, 0, len(files))
	for i := range files {
		at[files[i].Path] = &files[i]
		paths = append(paths, files[i].Path)
	}
	tree := site.TreeOutput
	if w.Release.Rendered && w.Manages {
		tree = site.TreeSource
	}
	// A release holds only the files that differ from the one before it, or
	// all of them, so a file changed where its content is not that of the
	// release that named it last. The files read into a release are compared
	// as the release keeps them.
	rows, err := s.DB.QueryContext(ctx, `
		WITH named AS (
		  SELECT f.path, r.number, r.created_at, r.created_by, CASE WHEN f.removed THEN '' ELSE f.sha256 END AS what
		    FROM site_release_files f JOIN site_releases r ON r.id = f.release_id
		   WHERE r.site_id = $1 AND r.number <= $2 AND r.pruned_at IS NULL AND f.tree = $3 AND f.path = ANY($4)
		  UNION ALL
		  SELECT d.path, r.number, r.created_at, r.created_by, d.what
		    FROM site_releases r CROSS JOIN LATERAL (VALUES
		         ('_redirects', md5(r.redirects::text)), ('_headers', md5(r.headers::text)), ('_application', md5(COALESCE(r.contract::text, '')))) d (path, what)
		   WHERE r.site_id = $1 AND r.number <= $2 AND r.pruned_at IS NULL AND d.path = ANY($4)
		), changed AS (
		  SELECT *, LAG(what) OVER (PARTITION BY path ORDER BY number) IS DISTINCT FROM what AS differs FROM named
		)
		SELECT DISTINCT ON (path) path, number, created_at, created_by,
		       EXISTS (SELECT 1 FROM site_releases p WHERE p.site_id = $1 AND p.number = changed.number - 1 AND p.pruned_at IS NOT NULL)
		  FROM changed WHERE differs ORDER BY path, number DESC`, w.Site.ID, w.Release.Number, tree, pq.Array(paths))
	if err != nil {
		return fmt.Errorf("reading when files changed: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var name, by string
		var number int
		var when time.Time
		var before bool
		if err := rows.Scan(&name, &number, &when, &by, &before); err != nil {
			return fmt.Errorf("reading when files changed: %w", err)
		}
		if f := at[name]; f != nil {
			f.ChangedAt, f.ChangedBy, f.ChangedIn, f.Before = &when, by, number, before
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading when files changed: %w", err)
	}
	return nil
}

// Line is a line of text that a search found.
type Line struct {
	Path string `json:"path" example:"index.html"`
	Line int    `json:"line" example:"18"`
	Text string `json:"text" example:"<p>Our stores are open until 20:00.</p>"`
}

// Found is what a search of a site's files found.
type Found struct {
	Release int `json:"release" example:"19"`
	// Names are the first files whose name has the words, the ones whose name
	// starts with them first, and NamesTotal how many there are.
	Names      []File `json:"names"`
	NamesTotal int    `json:"names_total" example:"1"`
	// Lines are the lines of text with the words, by file. LinesTotal is how
	// many there are, and Next the offset to ask for the next ones.
	Lines      []Line `json:"lines"`
	LinesTotal int    `json:"lines_total" example:"5"`
	Next       int    `json:"next,omitempty" example:"50"`
	// Skipped is how many files were not looked through, because they are not
	// text or are too large.
	Skipped int `json:"skipped" example:"5"`
}

const (
	// maxQuery bounds a search, and minText is where looking in texts begins.
	maxQuery = 200
	minText  = 2
	// foundNames and foundLines are how much a search answers at once.
	foundNames = 50
	foundLines = 50
	// maxLine bounds the line shown.
	maxLine = 300
)

// Search looks for words in the names and the texts of files.
func (s *Service) Search(ctx context.Context, actor sitesvc.Actor, ref site.Ref, query string, offset int) (*Found, error) {
	query = strings.TrimSpace(query)
	if n := len([]rune(query)); n == 0 || n > maxQuery {
		return nil, &listquery.RefusedError{Msg: fmt.Sprintf("q: from 1 to %d characters", maxQuery)}
	}
	w, err := s.Sites.Working(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	low := strings.ToLower(query)
	out := &Found{Release: w.Release.Number, Names: named(sitetree.Files(w.Release, w.Files, ""), low), Lines: []Line{}}
	out.NamesTotal = len(out.Names)
	out.Names = out.Names[:min(len(out.Names), foundNames)]
	if err := s.dates(ctx, w, out.Names); err != nil {
		return nil, err
	}
	if len([]rune(query)) < minText {
		return out, nil
	}
	none := 0
	got, err := s.Sites.LocateTree(ctx, actor, ref, textpatch.LocateQuery{Pattern: "(?i)" + regexp.QuoteMeta(query), ContextLines: &none, Limit: foundLines},
		sitepatch.Page{Offset: max(offset, 0), Release: w.Release.Number})
	if err != nil {
		return nil, err
	}
	out.LinesTotal, out.Next, out.Skipped = got.Count, got.NextOffset, got.FilesSkipped
	for _, f := range got.Files {
		for _, m := range f.Matches {
			for _, l := range m.Lines {
				out.Lines = append(out.Lines, Line{Path: f.Path, Line: l.Number, Text: shorten(l.Text, low)})
			}
		}
	}
	return out, nil
}

// named are the files whose name has the words, those that start with them
// first.
func named(all []site.File, low string) []File {
	out := []File{}
	for _, f := range all {
		if strings.Contains(strings.ToLower(f.Path), low) {
			out = append(out, File{File: f, Name: path.Base(f.Path)})
		}
	}
	starts := func(f File) int {
		if strings.HasPrefix(strings.ToLower(f.Name), low) {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(out, func(a, b File) int { return cmp.Compare(starts(a), starts(b)) })
	return out
}

// shorten is the part of a line around what was found.
func shorten(line, low string) string {
	text := []rune(strings.TrimSpace(line))
	if len(text) <= maxLine {
		return string(text)
	}
	at := strings.Index(strings.ToLower(string(text)), low)
	from := min(max(len([]rune(strings.ToLower(string(text))[:max(at, 0)]))-maxLine/3, 0), len(text)-maxLine)
	return string(text[from : from+maxLine])
}
