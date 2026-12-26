package projectpages

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkundo"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// The most a page holds.
const (
	maxTitle   = project.MaxPageTitle
	maxSummary = 300
	maxTags    = 20
	maxTag     = 50
	maxChange  = 200
)

// keyPage names a page in the audit log and the log.
const keyPage = "page"

// kindDeleted is the undo of a deleted page.
const kindDeleted = "project_page_deleted"

// Text is what a person writes on a page.
type Text struct {
	Title   string   `json:"title" example:"When a card is refused" validate:"required"`
	Summary string   `json:"summary" example:"What to say, and what to try next."`
	Body    string   `json:"body"`
	Tags    []string `json:"tags" example:"tills"`
	// Under is the page it stands under, "" for the top. A save without it
	// leaves the page where it is.
	Under *string `json:"under,omitempty" example:"kp_01HK7R8Y"`
	// ChangeSummary is what was changed, for the list of versions.
	ChangeSummary string `json:"change_summary,omitempty" example:"The new phone number"`
}

// Saved is a page after a change, with its text and its place.
type Saved struct {
	Row
	Body string `json:"body"`
	// UsedBy is the project's work items whose text names the page.
	UsedBy []User `json:"used_by"`
}

func refused(format string, args ...any) error {
	return &project.RefusedError{Msg: fmt.Sprintf(format, args...)}
}

// tidy takes the spaces off the ends, and empty and repeated tags out.
func (t *Text) tidy() {
	t.Title, t.Summary = strings.TrimSpace(t.Title), strings.TrimSpace(t.Summary)
	tags := []string{}
	for _, tag := range t.Tags {
		if tag = strings.TrimSpace(tag); tag != "" && !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
	}
	t.Tags = tags
}

// check refuses a text that is longer than a page holds. What was already
// longer than that may be saved as it is.
func (t *Text) check(was *knowledgepage.Page) error {
	t.tidy()
	if t.Title == "" {
		return refused("Give the page a title.")
	}
	if t.Body != was.Body && len(t.Body) > project.MaxPageBody {
		return refused("The text is longer than 1 MB. Move a part of it to another page.")
	}
	long := func(text, old string, most int) bool { return text != old && utf8.RuneCountInString(text) > most }
	for _, l := range []struct {
		over bool
		msg  string
		most int
	}{
		{long(t.Title, was.Title, maxTitle), "A title can have at most %d characters.", maxTitle},
		{long(t.Summary, was.Summary, maxSummary), "A summary can have at most %d characters.", maxSummary},
		{long(t.ChangeSummary, "", maxChange), "What you changed can have at most %d characters.", maxChange},
		{!slices.Equal(t.Tags, was.Tags) && len(t.Tags) > maxTags, "A page can have at most %d tags.", maxTags},
		{slices.ContainsFunc(t.Tags, func(tag string) bool { return !slices.Contains(was.Tags, tag) && long(tag, "", maxTag) }), "A tag can have at most %d characters.", maxTag},
	} {
		if l.over {
			return refused(l.msg, l.most)
		}
	}
	return nil
}

// changes reports whether saving t makes a new version of was.
func (t *Text) changes(was *knowledgepage.Page) bool {
	return t.Title != was.Title || t.Summary != was.Summary || t.Body != was.Body || !slices.Equal(t.Tags, was.Tags)
}

// New is a page to add.
type New struct {
	Text
	// Brief makes it the brief of a project that has none.
	Brief bool `json:"brief,omitempty"`
}

// Create adds a page to a project.
func (s *Service) Create(ctx context.Context, actor project.Actor, id string, in New) (*Saved, error) {
	p, err := s.Projects.Open(ctx, actor, id, project.RoleMember, "adding a page")
	if err != nil {
		return nil, err
	}
	if in.Brief {
		if err := s.briefless(ctx, p); err != nil {
			return nil, err
		}
		in.Under = nil
	}
	if err := in.check(&knowledgepage.Page{}); err != nil {
		return nil, err
	}
	page := knowledgepage.Page{
		ID: knowledgepage.NewID(), Title: in.Title, Summary: in.Summary, Body: in.Body, Tags: in.Tags,
		CreatedBy: actor.Email, CreatedEmail: actor.Email, UpdatedBy: actor.Email, ProjectID: id,
	}
	if in.Under != nil {
		if err := s.placeable(ctx, id, "", *in.Under); err != nil {
			return nil, err
		}
		page.ParentPageID = *in.Under
	}
	if err := s.Store.Insert(s.Within(ctx, id), page); err != nil {
		return nil, fmt.Errorf("adding a page: %w", err)
	}
	if in.Brief {
		if err := s.Projects.Repo.SetBrief(ctx, id, page.ID); err != nil {
			return nil, err
		}
	}
	s.refer(ctx, page.ID, id, page.Body)
	s.Projects.Note(ctx, actor, "add_page", id, map[string]any{keyPage: page.ID, "title": page.Title})
	return s.Read(ctx, actor, id, page.ID)
}

// briefless refuses a project that has a brief.
func (s *Service) briefless(ctx context.Context, p *project.Opened) error {
	brief, err := s.brief(ctx, p)
	if err != nil {
		return err
	}
	if brief != "" {
		return refused("This project has a brief already. Look at the list again.")
	}
	return nil
}

// Read is one page of a project with its text and its place.
func (s *Service) Read(ctx context.Context, actor project.Actor, id, page string) (*Saved, error) {
	opened, err := s.Projects.Open(ctx, actor, id, project.RoleViewer, "reading its pages")
	if err != nil {
		return nil, err
	}
	p, err := s.own(ctx, id, page)
	if err != nil {
		return nil, err
	}
	own, err := s.tree(ctx, opened, "")
	if err != nil {
		return nil, err
	}
	n := slices.IndexFunc(own, func(r Row) bool { return r.ID == page })
	if n < 0 {
		return nil, project.ErrNotFound
	}
	users, err := s.usedBy(ctx, id, page)
	if err != nil {
		return nil, err
	}
	return &Saved{Row: own[n], Body: p.Body, UsedBy: users}, nil
}

// Revision is one version of a page in its list, without its text.
type Revision struct {
	Version   int       `json:"version" example:"6"`
	Title     string    `json:"title" example:"When a card is refused"`
	Note      string    `json:"change_summary" example:"The new phone number"`
	By        string    `json:"created_by" example:"priya@example.com"`
	At        time.Time `json:"created_at"`
	Assistant bool      `json:"by_agent"`
	// Current is the version people read now.
	Current bool `json:"current"`
}

// versionsAtOnce is how many versions one request lists.
const versionsAtOnce = 50

// Versions lists the versions of a page of the project without their text, the
// newest first, and how many there are.
func (s *Service) Versions(ctx context.Context, actor project.Actor, id, page string, skip int) ([]Revision, int, error) {
	if _, err := s.Projects.Open(ctx, actor, id, project.RoleViewer, "reading its pages"); err != nil {
		return nil, 0, err
	}
	if err := s.has(ctx, id, page); err != nil {
		return nil, 0, err
	}
	return s.Revisions(s.Within(ctx, id), page, versionsAtOnce, max(0, skip))
}

// Version is one version of a page of the project with its text.
func (s *Service) Version(ctx context.Context, actor project.Actor, id, page string, n int) (*knowledgepage.Version, error) {
	if _, err := s.Projects.Open(ctx, actor, id, project.RoleViewer, "reading its pages"); err != nil {
		return nil, err
	}
	if err := s.has(ctx, id, page); err != nil {
		return nil, err
	}
	v, err := s.Store.GetVersion(s.Within(ctx, id), page, n)
	if errors.Is(err, knowledgepage.ErrNotFound) {
		return nil, project.ErrNotFound
	}
	return v, err
}

var errBriefStays = refused("The brief stands first, so it cannot be moved.")

// Save writes the next version of a page and puts it where it says. A save that
// changes nothing of the text makes no version. One that began from an older
// version than the page has is refused, and nothing of it is kept.
func (s *Service) Save(ctx context.Context, actor project.Actor, id, page string, in Text) (*Saved, error) {
	p, err := s.Projects.Open(ctx, actor, id, project.RoleMember, "editing a page")
	if err != nil {
		return nil, err
	}
	was, err := s.own(ctx, id, page)
	if err != nil {
		return nil, err
	}
	if err := in.check(was); err != nil {
		return nil, err
	}
	move := in.Under != nil && *in.Under != was.ParentPageID
	if move {
		if err := s.movable(ctx, p, page, *in.Under); err != nil {
			return nil, err
		}
	}
	if in.changes(was) {
		if err := s.write(ctx, actor, id, page, in); err != nil {
			return nil, err
		}
		ctx = basedon.Without(ctx)
	}
	if move {
		return s.Move(ctx, actor, id, page, Place{Under: *in.Under})
	}
	return s.Read(ctx, actor, id, page)
}

// movable refuses a move that Move would refuse.
func (s *Service) movable(ctx context.Context, p *project.Opened, page, under string) error {
	if page == p.Project.BriefPageID {
		return errBriefStays
	}
	return s.placeable(ctx, p.Project.ID, page, under)
}

// write stores the next version of a page.
func (s *Service) write(ctx context.Context, actor project.Actor, id, page string, in Text) error {
	err := s.Store.Update(s.Within(ctx, id), page, knowledgepage.Update{
		Title: &in.Title, Summary: &in.Summary, Body: &in.Body, Tags: &in.Tags, UpdatedBy: actor.Email, ChangeSummary: in.ChangeSummary,
	})
	if errors.Is(err, knowledgepage.ErrNotFound) {
		return project.ErrNotFound
	}
	if err != nil {
		return err
	}
	s.refer(ctx, page, id, in.Body)
	s.Projects.Note(ctx, actor, "update_page", id, map[string]any{keyPage: page})
	return nil
}

// refer brings what a page's text refers to up to the text, as a save of any
// other knowledge page does. The text is saved whatever becomes of that.
func (s *Service) refer(ctx context.Context, page, id, body string) {
	if err := s.Store.ReplaceEntityRefsBySource(s.Within(ctx, id), page, knowledgepage.RefSourceInline, knowledgepage.ScanBodyRefs(body)); err != nil {
		slog.WarnContext(ctx, "the references of a project page could not be brought up to its text",
			keyPage, logsan.SanitizeForLog(page), "error", logsan.SanitizeForLog(err.Error()))
	}
}

// own is a live page of the project, and project.ErrNotFound for any other: an
// epic and a work item are changed as work and not as pages.
func (s *Service) own(ctx context.Context, id, page string) (*knowledgepage.Page, error) {
	if err := s.has(ctx, id, page); err != nil {
		return nil, err
	}
	p, err := s.Store.Get(s.Within(ctx, id), page)
	if errors.Is(err, knowledgepage.ErrNotFound) {
		return nil, project.ErrNotFound
	}
	return p, err
}

// has is nil for a page the project keeps.
func (s *Service) has(ctx context.Context, id, page string) error {
	rows, err := s.rows(ctx, sq.Expr("p.id = ? AND p.project_id = ?", page, id), "")
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return project.ErrNotFound
	}
	return nil
}

// Place is where a page goes: under a page of the project or at the top, and
// before another page there or last.
type Place struct {
	Under  string `json:"under" example:"kp_01HK7R8Y"`
	Before string `json:"before,omitempty" example:"kp_01HK7R8W"`
}

// Move puts a page of the project elsewhere in its tree, with the pages under
// it. Its text, its version and the day it was changed stay.
func (s *Service) Move(ctx context.Context, actor project.Actor, id, page string, to Place) (*Saved, error) {
	p, err := s.Projects.Open(ctx, actor, id, project.RoleMember, "moving a page")
	if err != nil {
		return nil, err
	}
	if page == p.Project.BriefPageID {
		return nil, errBriefStays
	}
	if err := s.changing(ctx, id, func(tx *sql.Tx) error {
		rows, err := places(ctx, tx, id, p.Project.BriefPageID)
		if err != nil {
			return err
		}
		from, err := put(ctx, tx, rows, page, to)
		if err != nil || from == to.Under {
			return err
		}
		moved := events(id, projectevent.PageMoved, actor, page)
		moved[0].From, moved[0].To = from, to.Under
		return projectevent.Write(ctx, tx, moved...)
	}); err != nil {
		return nil, err
	}
	s.Projects.Note(ctx, actor, "move_page", id, map[string]any{keyPage: page, "under": to.Under})
	return s.Read(ctx, actor, id, page)
}

// put moves page in rows, the pages of its project, and answers the page it
// stood under.
func put(ctx context.Context, tx *sql.Tx, rows []Row, page string, to Place) (from string, err error) {
	if err := placeable(rows, page, to.Under); err != nil {
		return "", err
	}
	at := slices.IndexFunc(rows, func(r Row) bool { return r.ID == page })
	if at < 0 {
		return "", project.ErrNotFound
	}
	order, err := reordered(rows, page, to)
	if err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE projects SET own_page_order = $2 WHERE id = (SELECT project_id FROM portal_knowledge_pages WHERE id = $1)`,
		page, pq.Array(order)); err != nil {
		return "", fmt.Errorf("order pages: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE portal_knowledge_pages SET parent_page_id = NULLIF($2, '')
		WHERE id = $1 AND COALESCE(parent_page_id, '') <> $2`, page, to.Under); err != nil {
		return "", fmt.Errorf("move page: %w", err)
	}
	return rows[at].ParentPageID, nil
}

// events are the same change to each of pages.
func events(id, action string, actor project.Actor, pages ...string) []projectevent.Event {
	out := make([]projectevent.Event, len(pages))
	for i, page := range pages {
		out[i] = projectevent.Event{Project: id, Action: action, Actor: actor.Email, SubjectKind: projectevent.SubjectPage, SubjectID: page}
	}
	return out
}

// changing runs change while no other change to the project's tree does.
func (s *Service) changing(ctx context.Context, id string, change func(tx *sql.Tx) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("change pages: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM projects WHERE id = $1 FOR UPDATE`, id); err != nil {
		return fmt.Errorf("change pages: %w", err)
	}
	if err := change(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("change pages: %w", err)
	}
	return nil
}

// places is the tree of a project's pages: which stands under which.
func places(ctx context.Context, tx *sql.Tx, id, brief string) ([]Row, error) {
	order, err := ownOrder(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, title, COALESCE(parent_page_id, '') FROM portal_knowledge_pages
		WHERE project_id = $1 AND deleted_at IS NULL AND work_kind IS NULL`, id)
	if err != nil {
		return nil, fmt.Errorf("read pages: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Row{}
	for rows.Next() {
		var r Row
		if err := rows.Scan(&r.ID, &r.Title, &r.ParentPageID); err != nil {
			return nil, fmt.Errorf("read pages: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read pages: %w", err)
	}
	return placed(out, brief, order), nil
}

func (s *Service) placeable(ctx context.Context, id, page, under string) error {
	if under == "" {
		return nil
	}
	return s.changing(ctx, id, func(tx *sql.Tx) error {
		rows, err := places(ctx, tx, id, "")
		if err != nil {
			return err
		}
		return placeable(rows, page, under)
	})
}

// placeable refuses a place that is not in rows, or that is the page itself or
// under it. A page of another project and no page at all read the same.
func placeable(rows []Row, page, under string) error {
	if under == "" {
		return nil
	}
	if !slices.ContainsFunc(rows, func(r Row) bool { return r.ID == under }) {
		return refused("A page can only stand under another page of this project.")
	}
	if slices.Contains(below(rows, page), under) {
		return refused("A page cannot stand under itself or under a page that is under it.")
	}
	return nil
}

// below is page and every page under it, in the order of rows, which holds each
// page before the ones under it.
func below(rows []Row, page string) []string {
	out := []string{page}
	for _, r := range rows {
		if r.ParentPageID != "" && slices.Contains(out, r.ParentPageID) {
			out = append(out, r.ID)
		}
	}
	return out
}

// reordered is the ids of rows in order, once page stands where to says.
func reordered(rows []Row, page string, to Place) ([]string, error) {
	order := []string{}
	for _, r := range rows {
		if r.ID != page {
			order = append(order, r.ID)
		}
	}
	if to.Before == "" {
		return append(order, page), nil
	}
	n := slices.IndexFunc(rows, func(r Row) bool { return r.ID == to.Before && r.ParentPageID == to.Under })
	if n < 0 || to.Before == page {
		return nil, refused("The page it should stand before is not there any more. Look at the list again.")
	}
	return slices.Insert(order, slices.Index(order, to.Before), page), nil
}

// Deleted is the answer to a deleted page.
type Deleted struct {
	// Pages is how many pages went, and Moved the ids of those that were under
	// it and stand one level up now.
	Pages int          `json:"pages" example:"1"`
	Moved []string     `json:"moved"`
	Undo  *undo.Ticket `json:"undo,omitempty"`
}

type before struct {
	Project string   `json:"project"`
	Pages   []string `json:"pages"`
	Moved   []string `json:"moved"`
}

// Delete takes a page out of the project. The pages under it move one level up,
// or go with it. It stays in Trash like any knowledge page.
func (s *Service) Delete(ctx context.Context, actor project.Actor, id, page string, withBelow bool) (*Deleted, error) {
	p, err := s.Projects.Open(ctx, actor, id, project.RoleMember, "deleting a page")
	if err != nil {
		return nil, err
	}
	out := &Deleted{Moved: []string{}}
	err = s.changing(ctx, id, func(tx *sql.Tx) error {
		rows, err := places(ctx, tx, id, p.Project.BriefPageID)
		if err != nil {
			return err
		}
		gone := []string{page}
		if withBelow {
			gone = below(rows, page)
		} else {
			out.Moved = rightBelow(rows, page)
		}
		out.Pages = len(gone)
		if err := remove(ctx, tx, rows, gone, out.Moved); err != nil {
			return err
		}
		if err := projectevent.Write(ctx, tx, events(id, projectevent.PageDeleted, actor, gone...)...); err != nil {
			return err
		}
		out.Undo, err = s.Steps.Keep(ctx, tx, undo.Step{Kind: kindDeleted, Subject: page, By: actor.Email, Before: before{Project: id, Pages: gone, Moved: out.Moved}})
		return err
	})
	if err != nil {
		return nil, err
	}
	s.Projects.Note(ctx, actor, "delete_page", id, map[string]any{keyPage: page, "pages": out.Pages})
	return out, nil
}

// rightBelow is the pages that stand directly under page.
func rightBelow(rows []Row, page string) []string {
	out := []string{}
	for _, r := range rows {
		if r.ParentPageID == page {
			out = append(out, r.ID)
		}
	}
	return out
}

// remove deletes gone, the first of them the page named, and puts the pages
// moved where that one stood.
func remove(ctx context.Context, tx *sql.Tx, rows []Row, gone, moved []string) error {
	at := slices.IndexFunc(rows, func(r Row) bool { return r.ID == gone[0] })
	if at < 0 {
		return project.ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `UPDATE portal_knowledge_pages SET deleted_at = NOW() WHERE id = ANY($1) AND deleted_at IS NULL`, pq.Array(gone)); err != nil {
		return fmt.Errorf("delete pages: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE portal_knowledge_pages SET parent_page_id = NULLIF($2, '') WHERE id = ANY($1)`, pq.Array(moved), rows[at].ParentPageID); err != nil {
		return fmt.Errorf("move pages up: %w", err)
	}
	return nil
}

// Register names how a deleted page comes back. It is called while the server
// is put together.
func (s *Service) Register() {
	s.Steps.Register(kindDeleted, undo.Route("DELETE", "/api/v1/portal/projects/{id}/pages/{page}"), linkundo.MayChange(s.Projects, s.Actor, "adding a page"), s.putBack)
}

// putBack brings the pages of a delete back, and those that were under the page
// under it again unless they were moved since.
func (s *Service) putBack(ctx context.Context, _, page string, raw json.RawMessage) error {
	var was before
	if err := json.Unmarshal(raw, &was); err != nil {
		return fmt.Errorf("read what was deleted: %w", err)
	}
	actor, ok := s.Actor(ctx)
	if !ok {
		return undo.ErrNotAllowed
	}
	return s.changing(ctx, was.Project, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			UPDATE portal_knowledge_pages t SET deleted_at = NULL,
			       slug = CASE WHEN EXISTS (SELECT 1 FROM portal_knowledge_pages o WHERE o.slug = t.slug AND o.deleted_at IS NULL) THEN NULL ELSE t.slug END
			 WHERE t.id = ANY($1) AND t.project_id = $2 AND t.deleted_at IS NOT NULL`, pq.Array(was.Pages), was.Project)
		if err != nil {
			return fmt.Errorf("bring pages back: %w", err)
		}
		if n, _ := res.RowsAffected(); int(n) != len(was.Pages) {
			return undo.ErrChanged
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE portal_knowledge_pages c SET parent_page_id = p.id FROM portal_knowledge_pages p
			 WHERE c.id = ANY($1) AND p.id = $2 AND c.parent_page_id IS NOT DISTINCT FROM p.parent_page_id AND c.deleted_at IS NULL`, pq.Array(was.Moved), page); err != nil {
			return fmt.Errorf("put pages under it again: %w", err)
		}
		return projectevent.Write(ctx, tx, events(was.Project, projectevent.PageRestored, actor, was.Pages...)...)
	})
}
