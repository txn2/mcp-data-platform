package discussion

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/platform/resourcescan"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Place is where a file uploaded into the discussion of a page, or a topic of a
// project, goes. Anybody who reads the project's library may add one, whatever
// their role: the folder is the discussion's, and nothing in the request chooses
// another. A place they cannot open answers as one that is not there.
func (s *Service) Place(ctx context.Context, c *resource.Claims, place, filename string) (*resource.NewResource, error) {
	pg, err := s.find(ctx, place)
	if resource.IsNotFound(err) || err == nil && !s.readsProject(c, pg.project) {
		return nil, errGone
	}
	if err != nil {
		return nil, err
	}
	return s.in(ctx, c, pg, filename)
}

// readsProject reports whether c reads the discussions and the library of a
// project, which is the team's and an administrator's, as its pages are.
func (s *Service) readsProject(c *resource.Claims, projectID string) bool {
	u := &access.User{UserID: c.Sub, Email: c.Email, Roles: c.Roles}
	return projectID != "" && portalperm.ReadsThreads(s.cfg.Reach.Access().Portal(u), c.IsAdmin) && resource.CanSeeLibrary(*c, resource.ScopeFilter{Scope: resource.ScopeProject, ScopeID: projectID})
}

// errArchived is what an archived item answers an upload with.
var errArchived = &threads.RefusedError{Status: http.StatusConflict, Msg: threads.ErrArchived.Error()}

// in is where a file goes in the folder of pg.
func (s *Service) in(ctx context.Context, c *resource.Claims, pg *page, filename string) (*resource.NewResource, error) {
	if pg.archived {
		return nil, errArchived
	}
	folder := pg.folder()
	name, err := s.freeName(ctx, pg.project, folder, filename)
	if err != nil {
		return nil, err
	}
	by := resource.PersonAddress(*c)
	return &resource.NewResource{
		Scope: resource.ScopeProject, ScopeID: pg.project, Path: folder, Filename: name,
		Description: pg.attachedTo(),
		Admit:       func(ctx context.Context, res *resource.Resource) error { return s.admit(ctx, pg, by, res) },
		NextName:    func(ctx context.Context) (string, error) { return s.freeName(ctx, pg.project, folder, filename) },
	}, nil
}

// attachedTo describes a file of the discussion where it is kept.
func (pg *page) attachedTo() string {
	if pg.chat {
		return "Sent in the chat of " + pg.title
	}
	if pg.id == "" {
		return "Attached to a topic of " + pg.title
	}
	return "Attached to the discussion of " + pg.name()
}

// freeName is filename, or the first of its numbered forms the folder does not
// hold: plan.pdf, plan-2.pdf.
func (s *Service) freeName(ctx context.Context, projectID, folder, filename string) (string, error) {
	ext := path.Ext(filename)
	stem := strings.TrimSuffix(filename, ext)
	var taken pq.StringArray
	if err := s.cfg.DB.QueryRowContext(ctx, `SELECT COALESCE(array_agg(filename), '{}') FROM resources
		WHERE scope = 'project' AND scope_id = $1 AND path = $2 AND right(filename, length($3)) = $3`,
		projectID, folder, ext).Scan(&taken); err != nil {
		return "", fmt.Errorf("reading the names in the folder of a discussion: %w", err)
	}
	held := map[string]bool{}
	for _, name := range taken {
		held[name] = true
	}
	name := filename
	for n := 2; held[name]; n++ {
		name = stem + "-" + strconv.Itoa(n) + ext
	}
	return name, nil
}

// admit has the stored file scanned, and notes it as one that waits to be
// posted. Without the note nothing would ever delete it, so a file that cannot
// be noted is not kept.
func (s *Service) admit(ctx context.Context, pg *page, by string, res *resource.Resource) error {
	if scan := s.Scan(); scan != nil {
		err := scan(ctx, res)
		if unclean, ok := errors.AsType[*resourcescan.UncleanError](err); ok {
			status, msg := unclean.Refused()
			return &threads.RefusedError{Status: status, Msg: msg}
		}
		if err != nil {
			return fmt.Errorf("admitting a file of a discussion: %w", err)
		}
	}
	if _, err := s.cfg.DB.ExecContext(ctx, `INSERT INTO portal_thread_uploads (resource_id, page_id, project_id, uploaded_by)
		VALUES ($1, NULLIF($2, ''), CASE WHEN $2 = '' THEN $3 END, $4)`,
		res.ID, pg.id, pg.project, by); err != nil {
		return fmt.Errorf("noting a file that waits to be posted: %w", err)
	}
	return nil
}

// Scan judges the stored content of a file of a discussion, each version of it
// too, and is nil on a deployment with no scanner.
func (s *Service) Scan() func(context.Context, *resource.Resource) error {
	return resourcescan.Discussion(s.cfg.Scanner, s.files.S3Client, s.files.S3Bucket)
}
