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

// Attach is the files references name, for a message the caller is about to
// write on a page of a project. A file of the project's own library is attached
// where it is. One from another library that the caller can open is copied into
// the discussion's folder, or nobody else in the project could open it.
func (s *Service) Attach(r *http.Request, pageID string, references []string) ([]threads.EventFile, error) {
	ctx := r.Context()
	if len(references) > maxFiles {
		return nil, &threads.RefusedError{Status: http.StatusBadRequest, Msg: fmt.Sprintf("a message takes at most %d files", maxFiles)}
	}
	pg, err := s.writable(ctx, pageID)
	if errors.Is(err, errGone) {
		return nil, &threads.RefusedError{Status: http.StatusBadRequest, Msg: "files are attached only to a message on a page, an epic or a work item of a project"}
	}
	if err != nil {
		return nil, err
	}
	if s.files.Store == nil {
		return nil, &threads.RefusedError{Status: http.StatusServiceUnavailable, Msg: "files cannot be attached here: this deployment keeps no Resources"}
	}
	c, err := s.claims(r)
	if err != nil {
		return nil, err
	}
	var out []threads.EventFile
	for _, ref := range references {
		res, err := s.ofProject(ctx, c, pg, ref)
		if err != nil {
			return nil, err
		}
		if f := fileOf(res); !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out, nil
}

// ofProject is the file a reference names, in the project's library.
func (s *Service) ofProject(ctx context.Context, c *resource.Claims, pg *page, ref string) (*resource.Resource, error) {
	res, err := s.named(ctx, c, ref)
	if err != nil || res.Scope == resource.ScopeProject && res.ScopeID == pg.project {
		return res, err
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
	WHERE f.page_id = $1 AND (NOT $2 OR t.visibility = 'shared')
	ORDER BY f.resource_id, f.added_at, f.id`

// pageFiles lists what was attached to a page, as the caller can open it.
func (s *Service) pageFiles(r *http.Request, pg *page, external bool) (PageFiles, error) {
	out := PageFiles{Files: []PageFile{}, ProjectID: pg.project, Folder: pg.folder(), WorkKey: pg.key, Leads: s.leads(r.Context(), pg.project)}
	rows, err := s.cfg.DB.QueryContext(r.Context(), pageFilesSQL, pg.id, external)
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
