package filelist

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Holds is what is in a library or a folder, its subfolders included.
type Holds struct {
	Files     int   `json:"files" example:"14"`
	SizeBytes int64 `json:"size_bytes" example:"48211000"`
	// NewestAt is when the file changed last was changed, null without files.
	NewestAt *time.Time `json:"newest_at"`
	// New is how many of the files are new, as in the list of files.
	New int `json:"new"`
}

// Library is a library the caller can open, or a group of them.
type Library struct {
	// Library is its name in ?library=.
	Library string `json:"library" example:"persona:analyst"`
	// Name is the project it belongs to.
	Name string `json:"name,omitempty" example:"Harbor Street store"`
	Holds
	// People is how many people a group of personal libraries has.
	People int `json:"people,omitempty" example:"5"`
	// MayAdd says whether the caller can add files to all of it, and Folders
	// the folders of Global where they can when they cannot.
	MayAdd  bool     `json:"may_add"`
	Folders []string `json:"may_add_folders,omitempty"`
}

// Libraries is every library the caller can open.
type Libraries struct {
	Items []Library `json:"items"`
}

// scopes counts the files of every library the caller can open.
func (c Caller) scopes() sq.SelectBuilder {
	return statement("resources.scope", "COALESCE(resources.scope_id, '')", "COUNT(*)", "COALESCE(SUM(resources.size_bytes), 0)", "MAX(resources.updated_at)").
		Column(sq.Expr("COUNT(*) FILTER (WHERE ?)", c.isNew())).
		From(files).JoinClause(c.withShares()).Where(live).Where(c.libraries(files)).GroupBy("1", "2")
}

// counts reads what all files add up to. The database takes longer to compile
// such a statement than to run it.
var counts = listquery.SQL{Interpreted: true}

func (c Caller) scopeRows(ctx context.Context, db *sql.DB) (map[resource.ScopeFilter]Holds, error) {
	out := map[resource.ScopeFilter]Holds{}
	err := counts.Read(ctx, db, c.scopes(), func(rows *sql.Rows) error {
		var l resource.ScopeFilter
		var h Holds
		if err := rows.Scan(&l.Scope, &l.ScopeID, &h.Files, &h.SizeBytes, &h.NewestAt, &h.New); err != nil {
			return fmt.Errorf("reading a library: %w", err)
		}
		out[l] = h
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("counting files: %w", err)
	}
	return out, nil
}

func (c Caller) sharedCount() sq.SelectBuilder {
	return statement("COUNT(*)", "COALESCE(SUM(resources.size_bytes), 0)", "MAX(sh.shared_at)").
		Column(sq.Expr("COUNT(*) FILTER (WHERE ?)", c.newToMe())).
		From(files).JoinClause(c.withShares()).Where(isShared).Where(live)
}

func (c Caller) sharedHolds(ctx context.Context, db *sql.DB) (h Holds, err error) {
	err = c.sharedCount().RunWith(db).QueryRowContext(ctx).
		Scan(&h.Files, &h.SizeBytes, &h.NewestAt, &h.New)
	if err != nil {
		return h, fmt.Errorf("counting shared files: %w", err)
	}
	return h, nil
}

func (h *Holds) add(more Holds) {
	h.Files += more.Files
	h.SizeBytes += more.SizeBytes
	h.New += more.New
	if more.NewestAt != nil && (h.NewestAt == nil || more.NewestAt.After(*h.NewestAt)) {
		h.NewestAt = more.NewestAt
	}
}

// Libraries reads every library the caller can open with what it holds. The
// newest file of what is shared with them is the one shared last.
func (s *Store) Libraries(ctx context.Context, c Caller) (*Libraries, error) {
	var by map[resource.ScopeFilter]Holds
	var shared Holds
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { by, err = c.scopeRows(gctx, s.DB); return err })
	g.Go(func() (err error) { shared, err = c.sharedHolds(gctx, s.DB); return err })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the libraries: %w", err)
	}
	tally := newTally(c, by)
	names, err := projectNames(ctx, s.DB, tally.projects)
	if err != nil {
		return nil, err
	}
	out := []Library{{Library: Mine, Holds: tally.mine, MayAdd: true}, {Library: SharedWith, Holds: shared}}
	if resource.CanSeeLibrary(c.Claims, resource.ScopeFilter{Scope: resource.ScopeGlobal}) {
		out = append(out, Library{
			Library: Global, Holds: by[resource.ScopeFilter{Scope: resource.ScopeGlobal}],
			MayAdd: resource.CanWriteScope(c.Claims, resource.ScopeGlobal, ""), Folders: c.Claims.GrantedFolders(),
		})
	}
	for _, name := range s.personas(c, tally.personas) {
		out = append(out, c.oneOf(resource.ScopeFilter{Scope: resource.ScopePersona, ScopeID: name}, "", by))
	}
	for _, id := range tally.projects {
		if name, live := names[id]; live {
			out = append(out, c.oneOf(resource.ScopeFilter{Scope: resource.ScopeProject, ScopeID: id}, name, by))
		}
	}
	if c.seesOutside() {
		out = append(out, Library{Library: Outside, Holds: tally.outside, People: tally.outsiders})
	}
	if c.Claims.IsAdmin {
		out = append(out, Library{Library: Colleagues, Holds: tally.colleagues, People: tally.colleaguesOf})
	}
	return &Libraries{Items: out}, nil
}

func (c Caller) oneOf(l resource.ScopeFilter, name string, by map[resource.ScopeFilter]Holds) Library {
	return Library{Library: string(l.Scope) + ":" + l.ScopeID, Name: name, Holds: by[l], MayAdd: resource.CanWriteScope(c.Claims, l.Scope, l.ScopeID)}
}

// tally sorts what each library holds into the places the page shows.
type tally struct {
	mine, outside, colleagues Holds
	outsiders, colleaguesOf   int
	personas, projects        []string
}

func newTally(c Caller, by map[resource.ScopeFilter]Holds) tally {
	var t tally
	own := c.own()
	for _, l := range resource.VisibleScopes(c.Claims) { // those with no file too
		t.place(l)
	}
	for l, h := range by {
		t.place(l)
		if l.Scope != resource.ScopeUser {
			continue
		}
		switch {
		case slices.Contains(own, l.ScopeID):
			t.mine.add(h)
		case slices.Contains(c.Outside, l.ScopeID):
			t.outside.add(h)
			t.outsiders++
		default:
			t.colleagues.add(h)
			t.colleaguesOf++
		}
	}
	slices.Sort(t.personas)
	slices.Sort(t.projects)
	t.personas, t.projects = slices.Compact(t.personas), slices.Compact(t.projects)
	return t
}

func (t *tally) place(l resource.ScopeFilter) {
	switch l.Scope {
	case resource.ScopePersona:
		t.personas = append(t.personas, l.ScopeID)
	case resource.ScopeProject:
		t.projects = append(t.projects, l.ScopeID)
	}
}

// personas is the personas whose library c opens: an administrator every one.
func (s *Store) personas(c Caller, seen []string) []string {
	if !c.Claims.IsAdmin || s.Personas == nil {
		return seen
	}
	all := append(s.Personas(), seen...)
	slices.Sort(all)
	return slices.Compact(all)
}

func projectNames(ctx context.Context, db *sql.DB, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT id, name FROM projects WHERE id = ANY($1::text[])`, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("reading the names of projects: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, fmt.Errorf("reading the names of projects: %w", err)
		}
		out[id] = name
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the names of projects: %w", err)
	}
	return out, nil
}

// Folder is a folder with what it holds.
type Folder struct {
	Library     string `json:"library" example:"mine"`
	LibraryName string `json:"library_name,omitempty"`
	Path        string `json:"path" example:"reports/weekly"`
	Name        string `json:"name" example:"weekly"`
	Description string `json:"description"`
	Holds
	// MayChange is to add files, and to rename, move and delete the folder.
	MayChange bool `json:"may_change"`
}

// Folders is the folders of a place, or those a search found.
type Folders struct {
	// Folder is the one asked for, null for a whole library or none.
	Folder *Folder  `json:"folder"`
	Items  []Folder `json:"items"`
	// Total is how many there are. Items ends at 10,000, and those a search
	// found at 500.
	Total int `json:"total" example:"3"`
}

// The most folders of a place, and the most a search finds.
const (
	maxFolders = 10_000
	maxFound   = 500
)

func mostFolders(words string) int {
	if words == "" {
		return maxFolders
	}
	return maxFound
}

// held is the files in each folder, with the folders made and empty.
func (c Caller) held(inFiles, stored sq.Sqlizer) sq.Sqlizer {
	return sq.Select("resources.scope", "COALESCE(resources.scope_id, '') AS scope_id", "resources.path", "COUNT(*) AS files", "SUM(resources.size_bytes) AS size",
		"MAX(resources.updated_at) AS newest").Column(sq.Expr("COUNT(*) FILTER (WHERE ?) AS fresh", c.isNew())).
		From(files).JoinClause(c.withShares()).Where(live).Where(inFiles).GroupBy("1", "2", "3").
		Suffix("UNION ALL").SuffixExpr(sq.Select("resource_folders.scope", "COALESCE(resource_folders.scope_id, '')", "resource_folders.path", "0", "0", "NULL", "0").
		From(folders).Where(stored))
}

// holding adds up what is held below a folder.
const holding = "SUM(files) AS files, SUM(size) AS size, MAX(newest) AS newest, SUM(fresh) AS fresh"

// directly counts what the folders directly in a place hold, with those below
// them, and what the place itself does. It reads each held folder once, however
// deep the library is.
func directly(p Place) sq.Sqlizer {
	deep := 1
	if p.Path != "" {
		deep += strings.Count(p.Path, "/") + 1
	}
	return sq.Expr(`folder AS (
	SELECT scope, scope_id, array_to_string((string_to_array(path, '/'))[1:?::int], '/') AS path, `+holding+` FROM held WHERE path <> ? GROUP BY 1, 2, 3
	UNION ALL SELECT scope, scope_id, ?::text, `+holding+` FROM held WHERE ?::text <> '' GROUP BY 1, 2
)`, deep, p.Path, p.Path, p.Path)
}

// eachFolder counts what every folder at any depth holds: the files in it and
// in those below it.
const eachFolder = `above AS (
	SELECT h.scope, h.scope_id, array_to_string(p.parts[1:n], '/') AS path, h.files, h.size, h.newest, h.fresh
	FROM held h, LATERAL (SELECT string_to_array(h.path, '/') AS parts) p, generate_series(1, cardinality(p.parts)) n
), folder AS (
	SELECT scope, scope_id, path, ` + holding + ` FROM above GROUP BY 1, 2, 3
)`

// foldersOf is the statement of Folders, over the files and the stored folders
// the two conditions leave.
func (c Caller) foldersOf(inFiles, stored sq.Sqlizer, p Place, words string) sq.SelectBuilder {
	counted := directly(p)
	if words != "" {
		counted = sq.Expr(eachFolder)
	}
	q := statement("f.scope", "f.scope_id", "f.path", "COALESCE(d.description, '')", "f.files", "f.size", "f.newest", "f.fresh", "COUNT(*) OVER ()").
		Prefix("WITH").PrefixExpr(sq.Expr("held AS (?), ?", c.held(inFiles, stored), counted)).From("folder f").
		LeftJoin("resource_folders d ON d.scope = f.scope AND COALESCE(d.scope_id, '') = f.scope_id AND d.path = f.path").
		OrderByClause("f.path <> ?", p.Path). // the folder asked for is there however many are in it
		OrderBy("LOWER(split_part(f.path, '/', -1))", "f.path", "f.scope", "f.scope_id").Suffix("LIMIT ?", mostFolders(words)+1)
	if words == "" {
		return q
	}
	if p.Path != "" { // the folders above the place are read with it
		q = q.Where("starts_with(f.path, ?)", p.Path+"/")
	}
	for w := range strings.FieldsSeq(words) {
		q = q.Where("strpos(LOWER(split_part(f.path, '/', -1) || ' ' || COALESCE(d.description, '')), ?) > 0", strings.ToLower(w))
	}
	return q
}

// Folders reads the folders directly in a place, and with words the folders
// at any depth whose name or description has every one. They are the folders of
// the libraries c opens.
func (s *Store) Folders(ctx context.Context, c Caller, p Place, words string) (*Folders, error) {
	out := &Folders{Items: []Folder{}}
	inFiles, err := c.at(ctx, s.DB, p, files)
	if err != nil {
		return nil, err
	}
	stored, err := c.at(ctx, s.DB, p, folders)
	if err != nil {
		return nil, err
	}
	// The folder of a file somebody shared is theirs to know.
	inFiles = sq.And{inFiles, c.libraries(files)}
	own, claims, all := c.own(), c.judged(nil), 0
	err = counts.Read(ctx, s.DB, c.foldersOf(inFiles, stored, p, words), func(rows *sql.Rows) error {
		var lib resource.ScopeFilter
		var f Folder
		if err := rows.Scan(&lib.Scope, &lib.ScopeID, &f.Path, &f.Description, &f.Files, &f.SizeBytes, &f.NewestAt, &f.New, &all); err != nil {
			return fmt.Errorf("reading a folder: %w", err)
		}
		f.Library, f.Name = nameOf(lib, own), f.Path[strings.LastIndex(f.Path, "/")+1:]
		f.MayChange = claims.CanWriteFolder(lib.Scope, lib.ScopeID, f.Path)
		out.take(f, p, words)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("reading folders: %w", err)
	}
	out.Total += all // take has counted down those that are none of their own
	return out, s.nameLibraries(ctx, out)
}

// take adds a folder that was read. A place that is two libraries, as My
// Resources can be, shows a folder both have as one.
func (o *Folders) take(f Folder, p Place, words string) {
	if words == "" && f.Path == p.Path {
		o.Total--
		if o.Folder == nil {
			o.Folder = &f
			return
		}
		o.Folder.join(f)
		return
	}
	// Folders of one path come one after the other.
	for i := len(o.Items) - 1; i >= 0 && o.Items[i].Path == f.Path; i-- {
		if o.Items[i].Library == f.Library {
			o.Items[i].join(f)
			o.Total--
			return
		}
	}
	if len(o.Items) < mostFolders(words) {
		o.Items = append(o.Items, f)
	}
}

func (f *Folder) join(more Folder) {
	f.add(more.Holds)
	if f.Description == "" {
		f.Description = more.Description
	}
}

// nameLibraries adds the names of the projects and people the folders are of.
func (s *Store) nameLibraries(ctx context.Context, o *Folders) error {
	var projects, people []string
	for i := range o.Items {
		kind, id, _ := strings.Cut(o.Items[i].Library, ":")
		switch kind {
		case string(resource.ScopeProject):
			projects = append(projects, id)
		case string(resource.ScopeUser):
			people = append(people, id)
		}
	}
	names, err := projectNames(ctx, s.DB, projects)
	if err != nil {
		return err
	}
	of, err := s.peopleNames(ctx, people)
	if err != nil {
		return err
	}
	for i := range o.Items {
		_, id, _ := strings.Cut(o.Items[i].Library, ":")
		o.Items[i].LibraryName = names[id] + of[id]
	}
	return nil
}
