// Package discussion is what the discussion of an epic, a work item or another
// page of a project, and a topic of a project (#3597), holds beside its text
// (#3595, #3596): the files attached to it, the reactions, and who follows it.
//
// A file is an ordinary resource of the project's library. The rows here only
// name it, so every read of one asks the library's own rule for the caller, and
// a comment never carries a link that would open it without that. A file is
// added through the one upload route of Resources, which asks Place where it
// goes: anybody who opens the project may attach one, a Viewer too, into that
// discussion's folder and nowhere else. The files of a project's topics are kept
// together, in the folder of all its discussions.
//
// Who may call the routes: anyone who can open the page or the thread, decided
// by internal/portal/threadreach on every request. A page or thread they cannot
// open answers as one that is not there. An archived epic or work item refuses
// every write.
package discussion

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/archivedwork"
	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcescan"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/threadreach"
	"github.com/txn2/mcp-data-platform/internal/project/workref"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// The kinds of target a thread with files and followers has: a page, and the
// project of a topic.
const (
	aboutPage    = "knowledge_page"
	aboutProject = "project"
)

// Config is what a Service reads from and asks.
type Config struct {
	DB      *sql.DB
	Threads threads.ThreadStore
	// Reach decides who opens a page and what a thread is about.
	Reach *threadreach.Reach
	// Leads reports whether the caller leads a project now.
	Leads func(ctx context.Context, u *access.User, projectID string) bool
	// Scanner admits each file attached.
	Scanner resourcescan.Scanner
}

// Service answers for the discussions of project pages.
type Service struct {
	cfg Config
	// files is the resource library, without a Store on a deployment that has
	// none, which attaches no files, and claimed the caller's claims on it.
	files   resource.Deps
	claimed resource.ClaimsExtractor
}

// New returns a Service over cfg.
func New(cfg Config) *Service { return &Service{cfg: cfg} }

// Keep gives the service the library its files are kept in, before it serves.
func (s *Service) Keep(files resource.Deps, claims resource.ClaimsExtractor) {
	s.files, s.claimed = files, claims
}

var _ threads.Discussion = (*Service)(nil)

// page is what a discussion is about: a page, or a project with its topics.
type page struct {
	// id is the page's, "" for a project, and title its title or the project's
	// name.
	id, title string
	// project is the project it belongs to, "" for a page of none, and key and
	// number what an epic or a work item is called by.
	project, key string
	number       int
	archived     bool
	// chat is set for the chat of the project, and general for the one of everyone,
	// which has no project.
	chat, general bool
}

// library is the library that the files of pg are in.
func (pg *page) library() (scope resource.Scope, id string) {
	if pg.general {
		return resource.ScopeGlobal, ""
	}
	return resource.ScopeProject, pg.project
}

// target is what a thread about it names.
func (pg *page) target() (kind, id string) {
	if pg.id == "" {
		return aboutProject, pg.project
	}
	return aboutPage, pg.id
}

const pageSQL = `SELECT p.title, COALESCE(p.project_id, ''), COALESCE(pr.work_key, ''), COALESCE(w.number, 0), w.archived_at IS NOT NULL
	FROM portal_knowledge_pages p
	LEFT JOIN projects pr ON pr.id = p.project_id
	LEFT JOIN project_work w ON w.page_id = p.id
	WHERE p.id = $1`

const (
	projectSQL = `SELECT name, id, COALESCE(work_key, ''), 0, FALSE FROM projects WHERE id = $1`
	chatSQL    = `SELECT name, id, COALESCE(work_key, ''), 0, status = 'archived' FROM projects WHERE id = $1`
)

// find reads what a place (threads.Thread.Place) names: nil for a page or a
// project that is not there.
func (s *Service) find(ctx context.Context, place string) (*page, error) {
	if place == placeOfGeneral {
		return &page{title: "General", chat: true, general: true}, nil
	}
	pg, read, id := page{id: place}, pageSQL, place
	if project, ok := threads.ProjectOfPlace(place); ok {
		pg, read, id = page{}, projectSQL, project
	} else if project, ok := strings.CutPrefix(place, chatPlace); ok {
		pg, read, id = page{chat: true}, chatSQL, project
	}
	err := s.cfg.DB.QueryRowContext(ctx, read, id).Scan(&pg.title, &pg.project, &pg.key, &pg.number, &pg.archived)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, sql.ErrNoRows
	}
	if err != nil {
		return nil, fmt.Errorf("reading what a discussion is about: %w", err)
	}
	return &pg, nil
}

// name is what a page is called by: its number, or its title.
func (pg *page) name() string {
	if pg.number > 0 {
		return workref.New(pg.key, pg.number)
	}
	return pg.title
}

// folder is the folder of the project's library that holds the files of the
// discussion: discussions/ops-42, or a page's title, and discussions for the
// topics of a project.
func (pg *page) folder() string {
	if pg.general {
		return libscope.GeneralChat
	}
	if pg.chat {
		return chatFolder
	}
	if pg.id == "" {
		return libscope.Discussions
	}
	if seg, ok := resource.FolderSegment(pg.name()); ok {
		return libscope.Discussions + "/" + seg
	}
	seg, _ := resource.FolderSegment(pg.id)
	return libscope.Discussions + "/" + seg
}

// Standing is what a place makes of the caller on ctx.
func (s *Service) Standing(ctx context.Context, place string) (threads.Standing, error) {
	pg, err := s.find(ctx, place)
	if errors.Is(err, sql.ErrNoRows) || err == nil && pg.project == "" {
		_, ofProject := threads.ProjectOfPlace(place)
		return threads.Standing{Closed: ofProject}, nil // a project that is gone is open to nobody
	}
	if err != nil {
		return threads.Standing{}, err
	}
	opens, err := s.callerOpens(ctx, pg)
	if err != nil {
		return threads.Standing{}, err
	}
	return threads.Standing{ProjectID: pg.project, Closed: !opens, Leads: opens && s.leads(ctx, pg.project)}, nil
}

// callerOpens reports whether the caller on ctx can open what pg is.
func (s *Service) callerOpens(ctx context.Context, pg *page) (bool, error) {
	kind, id := pg.target()
	opens, err := s.cfg.Reach.CallerOpens(ctx, kind, id)
	if err != nil {
		return false, fmt.Errorf("judging who opens a %s: %w", kind, err)
	}
	return opens, nil
}

func (s *Service) leads(ctx context.Context, projectID string) bool {
	u := access.GetUser(ctx)
	return u != nil && (s.cfg.Reach.Access().IsAdmin(u) || s.cfg.Leads != nil && s.cfg.Leads(ctx, u, projectID))
}

// errGone is what a page or a thread the caller cannot open answers, and one
// that was never there.
var errGone = &threads.RefusedError{Status: http.StatusNotFound, Msg: "this was deleted or you do not have access to it"}

// opened is a page of a project, or a project, the caller on ctx can open.
func (s *Service) opened(ctx context.Context, place string) (*page, error) {
	pg, err := s.find(ctx, place)
	if err == nil && pg.general {
		if !portalperm.ShowsChats(ctx) {
			return nil, errGone
		}
		return pg, nil
	}
	if errors.Is(err, sql.ErrNoRows) || err == nil && pg.project == "" {
		return nil, errGone
	}
	if err != nil {
		return nil, err
	}
	opens, err := s.callerOpens(ctx, pg)
	if err != nil {
		return nil, err
	}
	if !opens {
		return nil, errGone
	}
	return pg, nil
}

// writable is opened for a change: an archived item is only read.
func (s *Service) writable(ctx context.Context, place string) (*page, error) {
	pg, err := s.opened(ctx, place)
	if err == nil && pg.archived {
		return nil, archivedwork.ErrArchived
	}
	return pg, err
}

// thread is a thread the caller can open: one about something they reach and,
// for a person outside the organization, one that is shared with them.
func (s *Service) thread(ctx context.Context, id string) (*threads.Thread, error) {
	t, err := s.cfg.Threads.GetThread(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errGone
	}
	if err != nil {
		return nil, fmt.Errorf("reading a thread: %w", err)
	}
	u := access.GetUser(ctx)
	if t.Visibility != threads.VisibilityShared && s.external(u) {
		return nil, errGone
	}
	opens, err := s.cfg.Reach.CallerOpens(ctx, t.TargetType, t.TargetID())
	if err != nil {
		return nil, fmt.Errorf("judging who opens a thread: %w", err)
	}
	if !opens {
		return nil, errGone
	}
	return t, nil
}

func (s *Service) external(u *access.User) bool {
	return u != nil && s.cfg.Reach.Access().Portal(u).External
}

// caller is the address of the caller on ctx, "" for nobody and for a key
// without one.
func caller(ctx context.Context) string {
	if u := access.GetUser(ctx); u != nil {
		return strings.ToLower(strings.TrimSpace(u.Email))
	}
	return ""
}
