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

	"github.com/txn2/mcp-data-platform/internal/ftsquery"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/filekind"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Row is a file in the list.
type Row struct {
	ID       string `json:"id" example:"res_01HK7R9F"`
	Name     string `json:"name" example:"Sales by store"`
	Filename string `json:"filename" example:"sales-by-store.csv"`
	// Library and Path are where the file is, in the words of Place, and
	// LibraryName the person or the project it belongs to. A file the caller
	// has through a share alone is in "shared".
	Library     string `json:"library" example:"mine"`
	LibraryName string `json:"library_name,omitempty" example:"Harbor Street store"`
	Path        string `json:"path,omitempty" example:"reports/weekly"`
	Description string `json:"description"`
	// Kind is the kind of content, and Group the wider one: pictures,
	// documents, tables, media or other.
	Kind        string    `json:"kind" example:"csv"`
	Group       string    `json:"group" example:"tables"`
	ContentType string    `json:"content_type" example:"text/csv"`
	SizeBytes   int64     `json:"size_bytes" example:"91000"`
	Tags        []string  `json:"tags"`
	Version     int       `json:"version" example:"3"`
	CreatedAt   time.Time `json:"created_at"`
	// UpdatedAt is the version a change is based on (If-Match).
	UpdatedAt     time.Time  `json:"updated_at"`
	UploaderEmail string     `json:"uploader_email" example:"jordan@example.com"`
	ChangedBy     string     `json:"changed_by" example:"sam@example.com"`
	LastReadAt    *time.Time `json:"last_read_at"`
	VisibleFrom   *time.Time `json:"visible_from,omitempty"`
	VisibleUntil  *time.Time `json:"visible_until,omitempty"`
	// OnSite says that a site shows the folder the file is in.
	OnSite       bool `json:"on_site"`
	HasThumbnail bool `json:"has_thumbnail"`
	HasDark      bool `json:"has_dark_thumbnail"`
	// New is a file shared with the caller that they have not opened, or one
	// from somebody outside that nobody but them has.
	New bool `json:"new"`
	// MayChange is a new name, description, tags and content; MayMove is that,
	// and to move, share and delete it. MayDelete is to delete it alone: a file
	// a Viewer attached to a discussion is theirs to delete and not to move.
	MayChange bool   `json:"may_change"`
	MayMove   bool   `json:"may_move"`
	MayDelete bool   `json:"may_delete"`
	Shared    *Share `json:"shared,omitempty"`
	Found     *Found `json:"found,omitempty"`
	// Upload is set in the list by upload, on a row that stands for several
	// files: this one is the newest of them.
	Upload     *Upload                   `json:"upload,omitempty"`
	Projects   []project.Ref             `json:"projects"`
	Attributes []linkfilter.RowAttribute `json:"attributes"`
}

// Share is how a file came to the caller.
type Share struct {
	By string    `json:"by" example:"jordan@example.com"`
	At time.Time `json:"at"`
	// May is read or change, and Persona the persona it is shared with.
	May     string `json:"may" example:"read"`
	Persona string `json:"persona,omitempty" example:"analyst"`
}

// Found is where the words are in the text of the file, when they are not in
// its name, description, folder or tags.
type Found struct {
	Parts []Part `json:"parts"`
}

// Part is a piece of the text, Match one of the words that were typed.
type Part struct {
	Text  string `json:"text" example:"the opening of the "`
	Match bool   `json:"match,omitempty"`
}

// Page is a page of the list.
type Page struct {
	Items []Row `json:"items"`
	listquery.Counts
	Removed []string `json:"removed_filters"`
}

// Asked is a list asked for.
type Asked struct {
	listquery.Request
	Place Place
	// Attributes narrows to items with the attributes asked for.
	Attributes sq.Sqlizer
	// Only is Rows or Numbers for a part of the page, empty for all of it.
	Only string
	// ByUpload makes one row of what one person put into one folder within an
	// hour, and answers as Rows does.
	ByUpload bool
}

// The parts of a page. The rows are read in a moment and the numbers beside
// the filters are counted over every file, so a list asks for each by itself.
const (
	// Rows leaves out the values of the filters. Total is then the files up to
	// the end of the page, and one more, with Capped, when others follow.
	Rows = listquery.OnlyRows
	// Numbers leaves out the items.
	Numbers = "counts"
)

// Store reads the files.
type Store struct {
	DB *sql.DB
	// Everyone is each person who has signed in.
	Everyone func(ctx context.Context) ([]Person, error)
	// Personas is the name of every persona.
	Personas func() []string
}

const (
	filterKind     = "kind"
	filterGroup    = "group"
	filterTag      = "tag"
	filterPerson   = "person"
	filterChanged  = "changed"
	filterUnopened = "unopened"
	filterNew      = "new"
	filterMay      = "may"
	filterSharedBy = "shared_by"

	yes       = "yes"
	thirty    = "30d"
	mayRead   = "read"
	mayChange = "change"

	maxSearch = 500
	// ownProject is the project whose library a file is in, which it belongs to
	// without a link.
	ownProject = "CASE WHEN resources.scope = 'project' THEN resources.scope_id END"
	ownFiles   = "(SELECT own.id FROM resources own WHERE own.scope = 'project' AND own.scope_id = ANY(?::text[]))"
	// changedBy is the person a file was last changed by.
	changedBy = "COALESCE(NULLIF(resources.updated_by, ''), resources.uploader_email)"

	opensOf = "FROM portal_opens o WHERE o.target_type = 'resource' AND o.target_id = resources.id"
	// unread is a file nobody but its uploader has opened. A read is recorded
	// without who read it, so one that may be the uploader's own does not count.
	unread = `(NOT EXISTS (SELECT 1 ` + opensOf + ` AND o.user_id <> resources.uploader_sub)
		AND (resources.last_read_at IS NULL OR EXISTS (SELECT 1 ` + opensOf + ` AND o.user_id = resources.uploader_sub)))`
	unopened30 = `((resources.last_read_at IS NULL OR resources.last_read_at < NOW() - INTERVAL '30 days')
		AND NOT EXISTS (SELECT 1 ` + opensOf + ` AND o.last_opened_at >= NOW() - INTERVAL '30 days'))`
	// countedFrom is when opens of files were first counted: a file shared
	// before is not new to anyone.
	countedFrom = "(SELECT first_opened_at FROM portal_opens WHERE user_id = '*' AND target_type = 'resource' AND target_id = '*')"
)

// isNew is a file shared with the caller that they have not opened, and one
// from somebody outside that nobody here has.
func (c Caller) isNew() sq.Sqlizer {
	return sq.Expr("CASE WHEN ? THEN ? WHEN ? THEN "+unread+" ELSE FALSE END", c.sharedWith(), c.newToMe(), in(files, users(c.Outside)))
}

func (c Caller) newToMe() sq.Sqlizer {
	return sq.Expr("(sh.shared_at > COALESCE("+countedFrom+", '-infinity') AND NOT EXISTS (SELECT 1 "+opensOf+" AND o.user_id = ?))", c.Key)
}

func flag(name, value string, cond sq.Sqlizer) listquery.Filter {
	return listquery.Filter{Fixed: []string{value}, Match: func(values []string) (sq.Sqlizer, error) {
		for _, v := range values {
			if v != value {
				return nil, &listquery.RefusedError{Msg: "f." + name + " is " + value}
			}
		}
		return cond, nil
	}}
}

// tagsOf is the tags a file is filtered by, in small letters.
func tagsOf(column string) string {
	return "ARRAY(SELECT DISTINCT LOWER(t) FROM unnest(" + column + ") t WHERE t <> '' AND NOT starts_with(t, '_sys-'))"
}

// namedFirst is how many of named hold a file's own name.
const namedFirst = 3

// named are the columns a file is found by in any letters. Its text is found
// by the words of the full-text index.
var named = []string{"resources.display_name", "resources.filename", "resources.original_filename", "resources.description", seenPath, "array_to_string(resources.tags, ' ')"}

var (
	typed  = ftsquery.AllWords("?")
	inText = seenText + " @@ " + typed
)

// find is the condition that a file has the words. Those with them in the text
// are looked up in its index once. A file that is only shared with the caller
// is looked at without its folder, so that they do not find it by that, and one
// they cannot open is not looked at.
func (c Caller) find(text string) sq.Sqlizer {
	return sq.Or{listquery.Contains(text, named...), sq.Expr("CASE WHEN seen.library THEN resources.id IN (SELECT t.id "+withText+") WHEN ? THEN "+sharedText+" @@ "+typed+" ELSE FALSE END",
		text, c.sharedWith(), text)}
}

// withText is the files with the words in their text.
var withText = "FROM resources t WHERE t.deleted_at IS NULL AND t.search_fts @@ " + typed

// best puts the files with the words in the description, folder or tags before
// those with them in the text alone, the newest first, and the last by how well
// the text fits. That means reading all of a text, so only the newest of the
// files with the words are ranked: the others follow them.
func best(text string) sq.Sqlizer {
	return sq.Expr("CASE WHEN ? THEN 0 ELSE 1 END, CASE WHEN ? OR resources.updated_at < (SELECT t.updated_at "+withText+
		" ORDER BY t.updated_at DESC OFFSET ? LIMIT 1) THEN 0 ELSE ts_rank_cd("+seenText+", "+typed+") END DESC, resources.updated_at DESC",
		listquery.Contains(text, named...), listquery.Contains(text, named...), text, maxRanked, text)
}

// maxRanked is how many files are put in order by how well their text fits.
const maxRanked = 2000

// list describes the files c finds at a place.
func (c Caller) list(place sq.Sqlizer) listquery.SQL {
	l := listquery.SQL{
		From:        files,
		Join:        sq.ConcatExpr(c.withShares(), " ", c.seen()),
		Reach:       sq.And{sq.Expr(live), place},
		Default:     "LOWER(resources.display_name)",
		Tie:         fileID,
		Interpreted: true,
		Search:      c.find,
		Named:       named[:namedFirst],
		Best:        best,
		Filters: map[string]listquery.Filter{
			filterKind:     {Column: mimeType, Of: filekind.SQL},
			filterGroup:    {Column: mimeType, Of: filekind.GroupSQL},
			filterTag:      {Array: true, Column: "resources.tags", Of: tagsOf, Apart: true},
			filterPerson:   {Column: "LOWER(resources.uploader_email)"},
			filterChanged:  {Time: updatedAt},
			filterNew:      flag(filterNew, yes, c.isNew()),
			filterMay:      {Column: "CASE WHEN " + isShared + " THEN CASE WHEN sh.may = 'editor' THEN '" + mayChange + "' ELSE '" + mayRead + "' END ELSE '' END"},
			filterSharedBy: {Column: "LOWER(sh.shared_by)"},
		},
		Sorts: map[string]string{
			"name":    "LOWER(resources.display_name)",
			"changed": updatedAt,
			"size":    "resources.size_bytes",
			"person":  listquery.ByName(changedBy),
			"shared":  "sh.shared_at",
		},
	}
	if c.Claims.IsAdmin {
		l.Filters[filterUnopened] = flag(filterUnopened, thirty, sq.Expr(unopened30))
	}
	return l
}

// Fields are the filters and orders c has.
func (c Caller) Fields() listquery.Fields {
	f := c.list(sq.Expr("TRUE")).Fields()
	f.Filters = append(f.Filters, linkfilter.ProjectFilter)
	f.MaxSearch = maxSearch
	return f
}

// prepared is a list as the statements run it.
type prepared struct {
	req  listquery.Request
	list listquery.SQL
	// reach is the place asked for, among what the caller can open.
	reach    sq.Sqlizer
	projects *linkfilter.Projects
	removed  []string
}

func (s *Store) prepare(ctx context.Context, c Caller, in Asked) (*prepared, error) {
	place, err := c.at(ctx, s.DB, in.Place, files)
	if err != nil {
		return nil, err
	}
	out := &prepared{req: in.Request, list: c.list(place), reach: sq.And{sq.Expr(live), place}, removed: []string{}}
	if in.Place.Library == SharedWith {
		out.list.Default = "sh.shared_at DESC"
	}
	out.req.Filters = map[string][]string{}
	for name, values := range in.Filters {
		if name == filterTag || name == filterPerson || name == filterSharedBy {
			values = lowered(values)
		}
		out.req.Filters[name] = values
	}
	if in.Attributes != nil {
		out.list.Reach = sq.And{out.list.Reach, in.Attributes}
	}
	if out.projects, err = linkfilter.ProjectsOf(ctx, linkfilter.KindResource, fileID); err != nil {
		return nil, wrapped(err)
	}
	out.projects = out.projects.WithOwn(ownProject, ownFiles)
	out.list.Filters[linkfilter.ProjectFilter] = out.projects.Filter()
	if out.projects.Keep(&out.req) {
		out.removed = append(out.removed, linkfilter.ProjectFilter)
	}
	return out, nil
}

func lowered(values []string) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = strings.ToLower(strings.TrimSpace(v))
	}
	return out
}

func wrapped(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("listing files: %w", err)
}

// List answers a request for files.
func (s *Store) List(ctx context.Context, c Caller, in Asked) (*Page, error) {
	p, err := s.prepare(ctx, c, in)
	if err != nil {
		return nil, err
	}
	out := &Page{Items: []Row{}, Removed: p.removed}
	if in.ByUpload {
		return out, s.uploads(ctx, c, p, out)
	}
	if in.Only == Rows {
		return out, s.onlyRows(ctx, c, p, out)
	}
	g, gctx := errgroup.WithContext(ctx)
	if in.Only != Numbers {
		g.Go(func() (err error) { out.Items, err = s.rows(gctx, c, p); return err })
	}
	g.Go(func() (err error) { out.Counts, err = s.numbers(gctx, p); return err })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the list: %w", err)
	}
	return out, nil
}

// onlyRows reads the files of the page and whether others follow them.
func (s *Store) onlyRows(ctx context.Context, c Caller, p *prepared, out *Page) (err error) {
	p.req = p.req.PastPage()
	rows, err := s.rows(ctx, c, p)
	if err != nil {
		return err
	}
	out.Items, out.Counts = listquery.Cut(rows, p.req)
	return nil
}

// numbers counts the files and the values of each filter.
func (s *Store) numbers(ctx context.Context, p *prepared) (listquery.Counts, error) {
	var out listquery.Counts
	var byProject []listquery.Value
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { out, err = p.list.Count(gctx, s.DB, p.req); return wrapped(err) })
	g.Go(func() (err error) {
		byProject, err = p.projects.Count(gctx, s.DB, p.list, p.req)
		return wrapped(err)
	})
	if err := g.Wait(); err != nil {
		return out, fmt.Errorf("counting the files: %w", err)
	}
	out.Filters[linkfilter.ProjectFilter] = byProject
	filekind.Labels(out.Filters[filterKind])
	filekind.GroupLabels(out.Filters[filterGroup])
	for _, name := range []string{filterMay, filterSharedBy} { // files that are not shared with the caller have neither
		out.Filters[name] = slices.DeleteFunc(out.Filters[name], func(v listquery.Value) bool { return v.Value == "" })
	}
	return out, nil
}

// Place is where a file is in the list the request asks for.
func (s *Store) Place(ctx context.Context, c Caller, in Asked, id string) (listquery.Place, error) {
	p, err := s.prepare(ctx, c, in)
	if err != nil {
		return listquery.Place{}, err
	}
	out, err := p.list.Place(ctx, s.DB, p.req, fileID, id)
	return out, wrapped(err)
}

// ownerName is whose library or project a file is in.
var ownerName = `CASE resources.scope WHEN 'project' THEN (SELECT p.name FROM projects p WHERE p.id = resources.scope_id)
	WHEN 'user' THEN ` + listquery.NameOf(personOf) + ` ELSE '' END`

const personOf = "COALESCE((SELECT i.address FROM identity_subjects i WHERE i.subject = resources.scope_id AND i.from_person ORDER BY i.seen_at DESC LIMIT 1), resources.scope_id)"

// onPage is the files of the page in their order. What is shown of them is
// read after that, so that it is worked out for no other file.
func (s *Store) onPage(ctx context.Context, p *prepared) ([]string, error) {
	q, err := p.list.Rows(p.req, fileID)
	if err != nil {
		return nil, wrapped(err)
	}
	ids := []string{}
	err = p.list.Read(ctx, s.DB, q, func(rows *sql.Rows) error {
		ids = append(ids, "")
		return rows.Scan(&ids[len(ids)-1])
	})
	return ids, wrapped(err)
}

func (s *Store) rows(ctx context.Context, c Caller, p *prepared) ([]Row, error) {
	ids, err := s.onPage(ctx, p)
	if err != nil || len(ids) == 0 {
		return []Row{}, err
	}
	return s.described(ctx, c, p, ids)
}

// described is what the list shows of the files, in the order of ids.
func (s *Store) described(ctx context.Context, c Caller, p *prepared, ids []string) ([]Row, error) {
	out, err := s.these(ctx, c, ids, p.reach)
	if err != nil {
		return nil, err
	}
	return out, s.finish(ctx, c, out, p.req.Query)
}

// Some is the files among ids that c can open, in the order of ids, without
// their projects and attributes.
func (s *Store) Some(ctx context.Context, c Caller, ids []string) ([]Row, error) {
	if len(ids) == 0 {
		return []Row{}, nil
	}
	return s.these(ctx, c, ids, sq.And{sq.Expr(live), sq.Or{c.libraries(files), sq.Expr(isShared)}})
}

// these reads the files among ids that are within reach, in the order of ids.
func (s *Store) these(ctx context.Context, c Caller, ids []string, reach sq.Sqlizer) ([]Row, error) {
	place := map[string]int{}
	for i, id := range ids {
		place[id] = i
	}
	out, kept := make([]Row, len(ids)), make([]*resource.Resource, len(ids))
	list := listquery.SQL{From: files, Join: sq.ConcatExpr(c.withShares(), " ", c.seen()), Reach: sq.And{sq.Expr("resources.id = ANY(?::text[])", pq.Array(ids)), reach}, Interpreted: true}
	q, err := list.Rows(listquery.Request{Page: 1, PerPage: len(ids)}, ofFile...)
	if err != nil {
		return nil, wrapped(err)
	}
	err = list.Read(ctx, s.DB, q.Column(c.isNew()), func(rows *sql.Rows) error {
		r, file, err := scan(rows)
		if err != nil {
			return err
		}
		r.ChangedBy = access.Told(c.External, r.ChangedBy, r.UploaderEmail, c.Claims.Email)
		out[place[r.ID]], kept[place[r.ID]] = r, file
		return nil
	})
	if err != nil {
		return nil, wrapped(err)
	}
	// A file that was deleted or closed to the caller between the two reads.
	out = slices.DeleteFunc(out, func(r Row) bool { return r.ID == "" })
	kept = slices.DeleteFunc(kept, func(f *resource.Resource) bool { return f == nil })
	c.judge(out, kept)
	return out, nil
}

// ofFile is what is read of each file of a page, in the order scan takes it.
var ofFile = []string{
	fileID, "resources.display_name", "COALESCE(NULLIF(resources.original_filename, ''), resources.filename)", "resources.scope",
	"COALESCE(resources.scope_id, '')", "COALESCE(" + ownerName + ", '')", "resources.path", "LEFT(resources.description, 500)",
	mimeType, "resources.size_bytes", tagsShown, "(SELECT COALESCE(MAX(v.version), 1) FROM resource_versions v WHERE v.resource_id = resources.id)",
	"resources.created_at", updatedAt, "resources.uploader_sub", "resources.uploader_email", changedBy, "resources.last_read_at",
	"resources.visible_from", "resources.visible_until",
	`EXISTS (SELECT 1 FROM site_mounted_folders m WHERE m.scope = resources.scope AND COALESCE(m.scope_id, '') = COALESCE(resources.scope_id, '')
		AND (m.folder = '' OR resources.path = m.folder OR starts_with(resources.path, m.folder || '/')))`,
	"resources.thumbnail_s3_key <> ''", "resources.thumbnail_dark_s3_key <> ''",
	"sh.shared_by", "sh.shared_at", "sh.may", "sh.persona",
}

const tagsShown = "ARRAY(SELECT t FROM unnest(resources.tags) t WHERE t <> '' AND NOT starts_with(t, '_sys-'))"

func scan(rows *sql.Rows) (Row, *resource.Resource, error) {
	r, f := Row{}, &resource.Resource{}
	var by, may, persona sql.NullString
	var at sql.NullTime
	err := rows.Scan(&r.ID, &r.Name, &r.Filename, &f.Scope, &f.ScopeID, &r.LibraryName, &r.Path, &r.Description, &r.ContentType, &r.SizeBytes, pq.Array(&r.Tags),
		&r.Version, &r.CreatedAt, &r.UpdatedAt, &f.UploaderSub, &r.UploaderEmail, &r.ChangedBy, &r.LastReadAt, &r.VisibleFrom, &r.VisibleUntil,
		&r.OnSite, &r.HasThumbnail, &r.HasDark, &by, &at, &may, &persona, &r.New)
	if err != nil {
		return r, f, fmt.Errorf("reading a file: %w", err)
	}
	f.ID, f.Path, f.UploaderEmail = r.ID, r.Path, r.UploaderEmail
	r.Kind = filekind.Of(r.ContentType)
	r.Group = filekind.GroupOf(r.Kind)
	if r.Tags == nil {
		r.Tags = []string{}
	}
	if by.Valid {
		r.Shared = &Share{By: by.String, At: at.Time, May: mayRead, Persona: persona.String}
		if may.String == "editor" {
			r.Shared.May = mayChange
		}
	}
	return r, f, nil
}

// judge says what c may do with each file and where it is for them.
func (c Caller) judge(rows []Row, files []*resource.Resource) {
	shared := map[string]string{}
	for _, r := range rows {
		if r.Shared != nil {
			shared[r.ID] = "viewer"
			if r.Shared.May == mayChange {
				shared[r.ID] = "editor"
			}
		}
	}
	claims, own := c.judged(shared), c.own()
	for i, f := range files {
		r := &rows[i]
		r.MayMove = resource.CanModifyResource(claims, f)
		r.MayChange = resource.CanEditResource(claims, f)
		r.MayDelete = claims.CanChange(f)
		lib := resource.ScopeFilter{Scope: f.Scope, ScopeID: f.ScopeID}
		r.Library = nameOf(lib, own)
		if r.Library == Mine {
			r.LibraryName = ""
		}
		if !resource.CanSeeLibrary(claims, lib) { // the folder of a file somebody shared is theirs to know
			r.Library, r.LibraryName, r.Path = SharedWith, "", ""
		}
	}
}

// nameOf is a library in the words of Place.
func nameOf(l resource.ScopeFilter, own []string) string {
	switch {
	case l.Scope == resource.ScopeGlobal:
		return Global
	case l.Scope == resource.ScopeUser && slices.Contains(own, l.ScopeID):
		return Mine
	}
	return string(l.Scope) + ":" + l.ScopeID
}

func (s *Store) finish(ctx context.Context, c Caller, rows []Row, words string) error {
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
	}
	var linked map[string]linkfilter.Row
	var found map[string]*Found
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		linked, err = linkfilter.Rows(gctx, linkfilter.KindResource, ids)
		return wrapped(err)
	})
	if words != "" {
		g.Go(func() (err error) { found, err = s.around(gctx, c, ids, words); return err })
	}
	if err := g.Wait(); err != nil {
		return fmt.Errorf("reading what is beside the files: %w", err)
	}
	for i := range rows {
		r := &rows[i]
		r.Found = found[r.ID]
		r.Projects, r.Attributes = linked[r.ID].Projects, linked[r.ID].Attributes
		if r.Projects == nil {
			r.Projects = []project.Ref{}
		}
		if r.Attributes == nil {
			r.Attributes = []linkfilter.RowAttribute{}
		}
	}
	return nil
}

// A word in the text around it stands between these two, which no text has:
// Unicode keeps them for private use.
const (
	wordFrom = "\uE000"
	wordTo   = "\uE001"
)

// around is the text around the words, for the files among ids that have them
// in their text alone.
func (s *Store) around(ctx context.Context, c Caller, ids []string, words string) (map[string]*Found, error) {
	rows, err := statement(fileID).
		Column("ts_headline('english', resources.content_text, "+typed+", 'StartSel="+wordFrom+", StopSel="+wordTo+", MaxFragments=1, MaxWords=28, MinWords=12')", words).
		From(files).JoinClause(c.seen()).Where("resources.id = ANY(?::text[])", pq.Array(ids)).Where("resources.content_text <> ''").Where(inText, words).
		Where(sq.Expr("NOT (?)", listquery.Contains(words, named...))).RunWith(s.DB).QueryContext(ctx)
	if err != nil {
		return nil, wrapped(err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]*Found{}
	for rows.Next() {
		var id, text string
		if err := rows.Scan(&id, &text); err != nil {
			return nil, wrapped(err)
		}
		if parts := partsOf(text); len(parts) > 0 {
			out[id] = &Found{Parts: parts}
		}
	}
	return out, wrapped(rows.Err())
}

// partsOf splits a text at its marked words, none when it has none.
func partsOf(text string) []Part {
	if !strings.Contains(text, wordFrom) {
		return nil
	}
	var parts []Part
	for text != "" {
		before, rest, _ := strings.Cut(text, wordFrom)
		if before != "" {
			parts = append(parts, Part{Text: before})
		}
		word, after, _ := strings.Cut(rest, wordTo)
		if word != "" {
			parts = append(parts, Part{Text: word, Match: true})
		}
		text = after
	}
	return parts
}
