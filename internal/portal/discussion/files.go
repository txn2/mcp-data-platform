package discussion

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/platform/resourcewrite"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// maxFiles is how many files one message takes.
const maxFiles = 20

// attached is one file of one message, as it was named when it was posted.
type attached struct{ resourceID, name string }

// Fill adds to events their files and reactions. A file is read as the caller
// may read it now: one that was deleted, or that they may not open, keeps the
// name it was posted with and says so. A deleted message says only how many of
// its files are kept.
func (s *Service) Fill(r *http.Request, events []threads.ThreadEvent) error {
	ids := make([]string, 0, len(events))
	for i := range events {
		ids = append(ids, events[i].ID)
	}
	if len(ids) == 0 {
		return nil
	}
	files, err := s.filesOf(r.Context(), ids)
	if err != nil {
		return err
	}
	reactions, err := s.reactionsOf(r.Context(), ids)
	if err != nil {
		return err
	}
	open, err := s.openable(r, files)
	if err != nil {
		return err
	}
	for i := range events {
		e := &events[i]
		if e.DeletedAt != nil {
			e.FilesKept = kept(files[e.ID], open)
			continue
		}
		e.Reactions = reactions[e.ID]
		for _, f := range files[e.ID] {
			e.Files = append(e.Files, open.as(f))
		}
	}
	return nil
}

func (s *Service) filesOf(ctx context.Context, eventIDs []string) (map[string][]attached, error) {
	rows, err := s.cfg.DB.QueryContext(ctx, `SELECT event_id, resource_id, name FROM portal_thread_files
		WHERE event_id = ANY($1) ORDER BY event_id, position, id`, pq.Array(eventIDs))
	if err != nil {
		return nil, fmt.Errorf("reading the files of messages: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]attached{}
	for rows.Next() {
		var event string
		var f attached
		if err := rows.Scan(&event, &f.resourceID, &f.name); err != nil {
			return nil, fmt.Errorf("reading a file of a message: %w", err)
		}
		out[event] = append(out[event], f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the files of messages: %w", err)
	}
	return out, nil
}

// library is the resources behind a set of attached files, as one caller may
// read them.
type library struct {
	claims *resource.Claims
	found  map[string]*resource.Resource
}

// openable reads the resources of files, and the caller's claims on them. A
// caller whose persona has no Resources opens none.
func (s *Service) openable(r *http.Request, files map[string][]attached) (library, error) {
	var ids []string
	for _, list := range files {
		for _, f := range list {
			ids = append(ids, f.resourceID)
		}
	}
	lib := library{}
	if len(ids) == 0 {
		return lib, nil
	}
	if s.files.Store == nil {
		return lib, nil
	}
	var err error
	if lib.found, err = s.files.Store.GetByIDs(r.Context(), slices.Compact(slices.Sorted(slices.Values(ids)))); err != nil {
		return lib, fmt.Errorf("reading the files of a discussion: %w", err)
	}
	lib.claims, err = s.claims(r)
	return lib, err
}

// claims are the caller's claims on the library to read with, whatever the
// request writes: ones that open nothing for a caller whose persona has no
// Resources.
func (s *Service) claims(r *http.Request) (*resource.Claims, error) {
	read := r.Clone(r.Context())
	read.Method = http.MethodGet
	c, err := s.claimed(read)
	if errors.Is(err, resource.ErrForbidden) {
		return &resource.Claims{NoGlobal: true}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading who opens the files of a discussion: %w", err)
	}
	return c, nil
}

func (l library) opens(res *resource.Resource) bool {
	return l.claims != nil && resource.CanAccessResource(*l.claims, res)
}

// as is an attached file as the caller reads it.
func (l library) as(f attached) threads.EventFile {
	out := threads.EventFile{ResourceID: f.resourceID, Name: f.name}
	res := l.found[f.resourceID]
	switch {
	case res == nil:
		out.Unavailable = threads.FileDeleted
	case !l.opens(res):
		out.Unavailable = threads.FileNoAccess
	default:
		return fileOf(res)
	}
	return out
}

func fileOf(res *resource.Resource) threads.EventFile {
	return threads.EventFile{
		ResourceID: res.ID, Name: cmp.Or(res.DisplayName, res.Filename), MIMEType: res.MIMEType, SizeBytes: res.SizeBytes,
	}
}

// kept is how many of the files of a deleted message are still there.
func kept(files []attached, l library) int {
	n := 0
	for _, f := range files {
		if l.found[f.resourceID] != nil {
			n++
		}
	}
	return n
}

// Attach is the files of a message the caller is about to write on a page of a
// project or in one of its topics: the ones m.References name, and the pictures
// that stand in its text (#3731). A file of the project's own library is attached
// where it is. One from another library that the caller can open is copied into
// the discussion's folder, or nobody else in the project could open it, and the
// text names the copy.
func (s *Service) Attach(r *http.Request, place string, m threads.Attaching) (threads.Attached, error) {
	ctx, out := r.Context(), threads.Attached{Body: m.Body}
	if len(m.References)+len(m.Placed()) > 2*maxFiles || len(m.References) > maxFiles {
		return out, tooMany()
	}
	pg, err := s.writable(ctx, place)
	if errors.Is(err, errGone) {
		return out, onlyFor(m, &threads.RefusedError{Status: http.StatusBadRequest, Msg: "files are attached only to a message on a page, an epic or a work item of a project, in one of its topics, or in a chat"})
	}
	if err != nil {
		return out, err
	}
	if s.files.Store == nil {
		return out, onlyFor(m, &threads.RefusedError{Status: http.StatusServiceUnavailable, Msg: "files cannot be attached here: this deployment keeps no Resources"})
	}
	c, err := s.claims(r)
	if err != nil {
		return out, err
	}
	return s.filesFor(ctx, c, pg, m)
}

// filesFor is Attach for a caller who may write on the page.
func (s *Service) filesFor(ctx context.Context, c *resource.Claims, pg *page, m threads.Attaching) (threads.Attached, error) {
	out := threads.Attached{Body: m.Body}
	found, err := s.asked(ctx, c, m)
	if err != nil {
		return out, err
	}
	if len(m.Has)+len(found) > maxFiles {
		return out, tooMany()
	}
	moved := map[string]string{}
	for _, res := range found {
		here, err := s.ofProject(ctx, c, pg, res)
		if err != nil {
			return out, err
		}
		if here.ID != res.ID {
			moved[res.ID] = here.ID
		}
		out.Files = append(out.Files, fileOf(here))
	}
	out.Body = threads.WithFilesMoved(m.Body, moved)
	return out, nil
}

func tooMany() error {
	return &threads.RefusedError{Status: http.StatusBadRequest, Msg: fmt.Sprintf("a message takes at most %d files, pictures in its text included", maxFiles)}
}

// onlyFor is refused for a message that attaches files. One that only shows
// pictures in its text is written as it is.
func onlyFor(m threads.Attaching, refused error) error {
	if len(m.References) == 0 {
		return nil
	}
	return refused
}

// asked is every file m names that it does not hold yet, once each. All of them
// are found before one is copied, so a message that is refused leaves nothing.
func (s *Service) asked(ctx context.Context, c *resource.Claims, m threads.Attaching) ([]*resource.Resource, error) {
	var out []*resource.Resource
	seen := map[string]bool{}
	for _, id := range m.Has {
		seen[id] = true
	}
	add := func(res *resource.Resource) {
		if !seen[res.ID] {
			seen[res.ID] = true
			out = append(out, res)
		}
	}
	for _, ref := range m.References {
		res, err := s.named(ctx, c, ref)
		if err != nil {
			return nil, err
		}
		add(res)
	}
	for _, id := range m.Placed() {
		if seen[id] {
			continue
		}
		res, err := s.named(ctx, c, id)
		if _, refused := errors.AsType[*threads.RefusedError](err); refused {
			continue
		}
		if err != nil {
			return nil, err
		}
		add(res)
	}
	return out, nil
}

// ofProject is a file in the library of what pg is: itself, or a copy of it.
func (s *Service) ofProject(ctx context.Context, c *resource.Claims, pg *page, res *resource.Resource) (*resource.Resource, error) {
	if scope, id := pg.library(); res.Scope == scope && res.ScopeID == id {
		return res, nil
	}
	return s.copied(ctx, c, pg, res)
}

// named is the file a reference names, when the caller can open it.
func (s *Service) named(ctx context.Context, c *resource.Claims, ref string) (*resource.Resource, error) {
	missing := &threads.RefusedError{Status: http.StatusBadRequest, Msg: fmt.Sprintf("there is no file %q you can open; name it by its id or its mcp:resource: reference", ref)}
	id := strings.TrimPrefix(refscheme.Canon(strings.TrimSpace(ref)), refscheme.Of("resource", ""))
	if id == "" {
		return nil, missing
	}
	res, err := c.Find(ctx, s.files.Store, s.files.URIScheme, id)
	if errors.Is(err, resource.ErrNoSuchResource) {
		return nil, missing
	}
	if err != nil {
		return nil, fmt.Errorf("reading a file to attach: %w", err)
	}
	return res, nil
}

// copied is a copy of a file in the folder of a discussion.
func (s *Service) copied(ctx context.Context, c *resource.Claims, pg *page, src *resource.Resource) (*resource.Resource, error) {
	to, err := s.in(ctx, c, pg, src.Filename)
	if err != nil {
		return nil, err
	}
	content, err := resourcewrite.Stored(ctx, s.files.S3Client, s.files.S3Bucket, src)
	if err != nil {
		return nil, fmt.Errorf("reading a file to attach: %w", err)
	}
	to.OriginalFilename, to.DisplayName = src.DownloadName(), cmp.Or(src.DisplayName, src.Filename)
	to.Description, to.Tags, to.Content = src.Description, src.Tags, content
	to.MIMEType, to.DeclaredMIMEType = src.MIMEType, src.MIMEType
	res, err := resource.CreateResource(ctx, s.files, c, *to)
	if err != nil {
		if refused, ok := errors.AsType[*threads.RefusedError](err); ok {
			return nil, refused
		}
		return nil, fmt.Errorf("copying a file into a discussion: %w", err)
	}
	if s.files.OnCreate != nil {
		s.files.OnCreate(res)
	}
	return res, nil
}

// PageFile is one file of an item's Files.
type PageFile struct {
	threads.EventFile
	// Path is the folder of the project's library it is in now.
	Path    string    `json:"path" example:"discussions/ops-42"`
	AddedBy string    `json:"added_by" example:"ana@example.com"`
	AddedAt time.Time `json:"added_at"`
}

// PageFiles is everything attached to an item that is still there, the newest
// first.
type PageFiles struct {
	Files []PageFile `json:"files"`
	// ProjectID and Folder are where the discussion's files are kept.
	ProjectID string `json:"project_id" example:"prj_4f1c"`
	Folder    string `json:"folder" example:"discussions/ops-42"`
	// WorkKey starts the numbers of the project's work items, so that OPS-42 in
	// a comment can be made a link.
	WorkKey string `json:"work_key" example:"OPS"`
	// Leads reports that the caller may delete what others wrote here.
	Leads bool `json:"leads"`
}

const pageFilesSQL = `SELECT DISTINCT ON (f.resource_id) f.resource_id, f.name, f.added_by, f.added_at
	FROM portal_thread_files f
	LEFT JOIN portal_thread_events e ON e.id = f.event_id
	LEFT JOIN portal_threads t ON t.id = e.thread_id
	WHERE (f.page_id = $1 OR $1 = '' AND f.project_id = $3) AND (NOT $2 OR t.visibility = 'shared')
	ORDER BY f.resource_id, f.added_at, f.id`

// pageFiles lists what was attached to a page, or in the topics of a project, as
// the caller can open it.
func (s *Service) pageFiles(r *http.Request, pg *page, external bool) (PageFiles, error) {
	out := PageFiles{Files: []PageFile{}, ProjectID: pg.project, Folder: pg.folder(), WorkKey: pg.key, Leads: s.leads(r.Context(), pg.project)}
	rows, err := s.cfg.DB.QueryContext(r.Context(), pageFilesSQL, pg.id, external, pg.project)
	if err != nil {
		return out, fmt.Errorf("listing the files of a discussion: %w", err)
	}
	defer func() { _ = rows.Close() }()
	files, listed := map[string][]attached{}, []PageFile{}
	for rows.Next() {
		var f PageFile
		if err := rows.Scan(&f.ResourceID, &f.Name, &f.AddedBy, &f.AddedAt); err != nil {
			return out, fmt.Errorf("reading a file of a discussion: %w", err)
		}
		files[pg.id] = append(files[pg.id], attached{f.ResourceID, f.Name})
		listed = append(listed, f)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return out, fmt.Errorf("listing the files of a discussion: %w", err)
	}
	lib, err := s.openable(r, files)
	if err != nil {
		return out, err
	}
	for _, f := range listed {
		res := lib.found[f.ResourceID]
		if res == nil || !lib.opens(res) {
			continue
		}
		f.EventFile, f.Path = fileOf(res), res.Path
		out.Files = append(out.Files, f)
	}
	slices.SortStableFunc(out.Files, func(a, b PageFile) int { return b.AddedAt.Compare(a.AddedAt) })
	return out, nil
}
