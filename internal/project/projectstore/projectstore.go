// Package projectstore keeps projects in PostgreSQL (#2892), and the history of
// each: a change writes its event in its own transaction (#3159).
package projectstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
)

// Store is the PostgreSQL store of projects.
type Store struct{ db *sql.DB }

// New returns the store over db.
func New(db *sql.DB) *Store { return &Store{db: db} }

// change runs do in one transaction and records the events it answers with
// what it changed. A change that changed nothing answers none.
func (s *Store) change(ctx context.Context, do func(tx *sql.Tx) ([]projectevent.Event, error)) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // committed below
	events, err := do(tx)
	if err != nil {
		return err
	}
	if err := projectevent.Write(ctx, tx, events...); err != nil {
		return err
	}
	return tx.Commit() //nolint:wrapcheck // the commit's own error
}

const projectColumns = `id, name, description, status, COALESCE(parent_id, ''), brief_page_id, created_by, created_at, updated_at, page_order, pinned_page_id`

func scanProject(row interface{ Scan(...any) error }) (*project.Project, error) {
	var p project.Project
	var order pq.StringArray
	if err := row.Scan(&p.ID, &p.Name, &p.Description, &p.Status, &p.ParentID, &p.BriefPageID, &p.CreatedBy, &p.CreatedAt, &p.UpdatedAt,
		&order, &p.PinnedPage); err != nil {
		return nil, err
	}
	p.PageOrder = []string(order)
	if p.PageOrder == nil {
		p.PageOrder = []string{}
	}
	p.Version = project.VersionOf(&p)
	return &p, nil
}

func (s *Store) queryProjects(ctx context.Context, q string, args ...any) ([]project.Project, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("read projects: %w", err)
	}
	defer rows.Close() //nolint:errcheck // read-only
	out := []project.Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, fmt.Errorf("read project: %w", err)
		}
		out = append(out, *p)
	}
	return out, rows.Err() //nolint:wrapcheck // the read's own error
}

// Insert records p with its first member, in one transaction.
func (s *Store) Insert(ctx context.Context, p *project.Project, first project.Member) error {
	return s.change(ctx, func(tx *sql.Tx) ([]projectevent.Event, error) {
		if p.ParentID != "" {
			if err := fits(ctx, tx, p.ID, p.ParentID); err != nil {
				return nil, err
			}
		}
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO projects (id, name, description, status, parent_id, brief_page_id, created_by)
			VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7) RETURNING created_at, updated_at`,
			p.ID, p.Name, p.Description, p.Status, p.ParentID, p.BriefPageID, p.CreatedBy).Scan(&p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, fmt.Errorf("record project: %w", err)
		}
		p.Version = project.VersionOf(p)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO project_members (project_id, email, persona, role, added_by) VALUES ($1, $2, $3, $4, $5)`,
			p.ID, first.Email, first.Persona, first.Role, first.AddedBy); err != nil {
			return nil, fmt.Errorf("record first member: %w", err)
		}
		return []projectevent.Event{{Project: p.ID, Action: projectevent.Created, Actor: p.CreatedBy}}, nil
	})
}

// Get is one project, project.ErrNotFound for none.
func (s *Store) Get(ctx context.Context, id string) (*project.Project, error) {
	p, err := scanProject(s.db.QueryRowContext(ctx, `SELECT `+projectColumns+` FROM projects WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, project.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read project: %w", err)
	}
	return p, nil
}

// Chain is id and its ancestors, nearest first.
func (s *Store) Chain(ctx context.Context, id string) ([]string, error) { return chain(ctx, s.db, id) }

// querier is the database, or a transaction of it.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func chain(ctx context.Context, on querier, id string) ([]string, error) {
	rows, err := on.QueryContext(ctx, `
		WITH RECURSIVE up(id, parent_id, depth) AS (
			SELECT id, parent_id, 0 FROM projects WHERE id = $1
			UNION ALL
			SELECT p.id, p.parent_id, up.depth + 1 FROM projects p JOIN up ON p.id = up.parent_id WHERE up.depth < 16)
		SELECT id FROM up ORDER BY depth`, id)
	if err != nil {
		return nil, fmt.Errorf("read project chain: %w", err)
	}
	defer rows.Close() //nolint:errcheck // read-only
	out := []string{}
	for rows.Next() {
		var pid string
		if err := rows.Scan(&pid); err != nil {
			return nil, fmt.Errorf("read project chain: %w", err)
		}
		out = append(out, pid)
	}
	return out, rows.Err() //nolint:wrapcheck // the read's own error
}

// Height is how many levels id and its descendants span: 1 for a leaf.
func (s *Store) Height(ctx context.Context, id string) (int, error) { return height(ctx, s.db, id) }

func height(ctx context.Context, on querier, id string) (int, error) {
	var h int
	err := on.QueryRowContext(ctx, `
		WITH RECURSIVE down(id, depth) AS (
			SELECT id, 1 FROM projects WHERE id = $1
			UNION ALL
			SELECT p.id, down.depth + 1 FROM projects p JOIN down ON p.parent_id = down.id WHERE down.depth < 16)
		SELECT COALESCE(MAX(depth), 0) FROM down`, id).Scan(&h)
	if err != nil {
		return 0, fmt.Errorf("read project height: %w", err)
	}
	return h, nil
}

// Visible is every project a person with this address and these personas
// sees: those whose team names them and every descendant of those.
func (s *Store) Visible(ctx context.Context, email string, personas []string) ([]project.Project, error) {
	return s.queryProjects(ctx, `
		WITH RECURSIVE seen(id, depth) AS (
			SELECT DISTINCT m.project_id, 0 FROM project_members m
			 WHERE (m.email <> '' AND lower(m.email) = lower($1)) OR (m.persona <> '' AND m.persona = ANY($2))
			UNION
			SELECT p.id, seen.depth + 1 FROM projects p JOIN seen ON p.parent_id = seen.id WHERE seen.depth < 16)
		SELECT `+projectColumns+` FROM projects WHERE id IN (SELECT id FROM seen) ORDER BY lower(name), id`,
		email, pq.Array(personas))
}

// All is every project, for an administrator.
func (s *Store) All(ctx context.Context) ([]project.Project, error) {
	return s.queryProjects(ctx, `SELECT `+projectColumns+` FROM projects ORDER BY lower(name), id`)
}

// lockTree makes the changes of which project stands under which wait for each
// other. It is taken before any row (see workversion's order of locks).
func lockTree(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('project_tree', 0))`); err != nil {
		return fmt.Errorf("hold the project tree: %w", err)
	}
	return nil
}

// fits refuses a place for the project id under parent as the tree stands under
// its lock.
func fits(ctx context.Context, tx *sql.Tx, id, parent string) error {
	if err := lockTree(ctx, tx); err != nil {
		return err
	}
	above, err := chain(ctx, tx, parent)
	if err != nil {
		return err
	}
	levels, err := height(ctx, tx, id)
	if err != nil {
		return err
	}
	var name string
	if err := tx.QueryRowContext(ctx, `SELECT name FROM projects WHERE id = $1`, parent).Scan(&name); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return project.ErrNotFound
		}
		return fmt.Errorf("read project: %w", err)
	}
	return project.Fits(id, max(levels, 1), name, above)
}

// place holds the project tree for a change of the project's parent, and refuses
// one it does not fit under. A close of days of the projects above it waits for
// it, and it for the close, also where it leaves them for none (#3737).
func place(ctx context.Context, tx *sql.Tx, id string, parent *string) error {
	switch {
	case parent == nil:
		return nil
	case *parent == "":
		return lockTree(ctx, tx)
	}
	return fits(ctx, tx, id, *parent)
}

// Update writes the fields in names for by onto the project as it is held, so a
// field somebody else changed meanwhile keeps their value, and records each one
// that changed.
func (s *Store) Update(ctx context.Context, id string, in project.Patch, by string) (*project.Project, error) {
	var p project.Project
	err := s.change(ctx, func(tx *sql.Tx) ([]projectevent.Event, error) {
		if err := place(ctx, tx, id, in.Parent); err != nil {
			return nil, err
		}
		was, err := scanProject(tx.QueryRowContext(ctx, `SELECT `+projectColumns+` FROM projects WHERE id = $1 FOR UPDATE`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return nil, project.ErrNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("read project: %w", err)
		}
		if err := unchanged(ctx, tx, was); err != nil {
			return nil, err
		}
		p = in.On(*was)
		if err := tx.QueryRowContext(ctx, `
			UPDATE projects SET name = $2, description = $3, status = $4, parent_id = NULLIF($5, ''), updated_at = NOW()
			 WHERE id = $1 RETURNING updated_at`, p.ID, p.Name, p.Description, p.Status, p.ParentID).Scan(&p.UpdatedAt); err != nil {
			return nil, fmt.Errorf("update project: %w", err)
		}
		p.Version = project.VersionOf(&p)
		return updated(was, &p, by), nil
	})
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// unchanged refuses a change that began from another version of the project than
// the one held, naming who changed it last (#3328).
func unchanged(ctx context.Context, tx *sql.Tx, was *project.Project) error {
	base, ok := basedon.Version(ctx)
	if !ok {
		return nil
	}
	var by string
	var at time.Time
	if base != was.Version {
		err := tx.QueryRowContext(ctx, `SELECT actor, created_at FROM project_events WHERE project_id = $1 AND action = ANY($2) ORDER BY created_at DESC, id DESC LIMIT 1`, was.ID,
			pq.Array([]string{projectevent.Renamed, projectevent.Described, projectevent.Archived, projectevent.Reopened, projectevent.Moved})).Scan(&by, &at)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("read who changed the project: %w", err)
		}
	}
	return basedon.Check(ctx, was.Version, by, at)
}

// updated is one event for each field of was that is changed.
func updated(was, is *project.Project, by string) []projectevent.Event {
	out := []projectevent.Event{}
	add := func(changed bool, e projectevent.Event) {
		if changed {
			e.Project, e.Actor = is.ID, by
			out = append(out, e)
		}
	}
	add(was.Name != is.Name, projectevent.Event{Action: projectevent.Renamed, From: was.Name, To: is.Name})
	add(was.Description != is.Description, projectevent.Event{Action: projectevent.Described})
	status := projectevent.Reopened
	if is.Status == project.StatusArchived {
		status = projectevent.Archived
	}
	add(was.Status != is.Status, projectevent.Event{Action: status, From: was.Status, To: is.Status})
	// The parent is named by its id: a reader who does not open it is told
	// only that the project moved.
	add(was.ParentID != is.ParentID, projectevent.Event{
		Action: projectevent.Moved, SubjectKind: projectevent.SubjectProject, SubjectID: is.ParentID, From: was.ParentID, To: is.ParentID,
	})
	return out
}

// SetPageArrangement records the order a lead set for the project's linked
// pages and the page pinned to the top (#3145).
func (s *Store) SetPageArrangement(ctx context.Context, id string, order []string, pinned string) error {
	if order == nil {
		order = []string{}
	}
	res, err := s.db.ExecContext(ctx, `UPDATE projects SET page_order = $2, pinned_page_id = $3, updated_at = NOW() WHERE id = $1`,
		id, pq.Array(order), pinned)
	if err != nil {
		return fmt.Errorf("record page order: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return project.ErrNotFound
	}
	return nil
}

// SetBrief records the knowledge page that says what the project is about.
func (s *Store) SetBrief(ctx context.Context, id, pageID string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE projects SET brief_page_id = $2 WHERE id = $1`, id, pageID); err != nil {
		return fmt.Errorf("record first page: %w", err)
	}
	return nil
}

// Delete removes a project, its team, values, links and relations, and marks
// its knowledge pages deleted, in one transaction. A project with children is
// refused by the parent key. Its name and who deleted it are kept for the people
// who could open it (#3316).
func (s *Store) Delete(ctx context.Context, id, by string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // committed below
	if err := lockWhole(ctx, tx, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE portal_knowledge_pages SET deleted_at = NOW() WHERE project_id = $1 AND deleted_at IS NULL`, id); err != nil {
		return fmt.Errorf("delete project pages: %w", err)
	}
	if _, err := tx.ExecContext(ctx, keepName, id, by); err != nil {
		return fmt.Errorf("keep the project's name: %w", err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM projects WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete project: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return project.ErrNotFound
	}
	return tx.Commit() //nolint:wrapcheck // the commit's own error
}

// lockWhole locks a project that is about to be deleted with everything a change
// of its work locks, in workversion's order: a delete and a change of an item
// wait for each other.
func lockWhole(ctx context.Context, tx *sql.Tx, id string) error {
	if err := lockTree(ctx, tx); err != nil {
		return err
	}
	for _, q := range []string{
		`SELECT 1 FROM project_work WHERE project_id = $1 OR sub_project_id = $1 ORDER BY kind, page_id FOR UPDATE`,
		`SELECT 1 FROM projects WHERE id = $1 FOR UPDATE`,
	} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return fmt.Errorf("hold the project: %w", err)
		}
	}
	return nil
}

// keepName records project $1, deleted by $2, with everyone its team and the
// teams above it named.
const keepName = `
	WITH RECURSIVE up(id, parent_id, depth) AS (
		SELECT id, parent_id, 0 FROM projects WHERE id = $1
		UNION ALL
		SELECT p.id, p.parent_id, up.depth + 1 FROM projects p JOIN up ON p.id = up.parent_id WHERE up.depth < 16)
	INSERT INTO deleted_projects (id, name, people, personas, deleted_by)
	SELECT p.id, p.name,
	       ARRAY(SELECT DISTINCT lower(m.email) FROM project_members m WHERE m.email <> '' AND m.project_id IN (SELECT id FROM up)),
	       ARRAY(SELECT DISTINCT m.persona FROM project_members m WHERE m.persona <> '' AND m.project_id IN (SELECT id FROM up)), $2
	  FROM projects p WHERE p.id = $1
	    ON CONFLICT (id) DO NOTHING`

// Gone is a deleted project, for someone who could open it (#3316).
type Gone struct {
	Name string    `json:"name" example:"Harbor Street"`
	By   string    `json:"deleted_by" example:"priya@example.com"`
	At   time.Time `json:"deleted_at"`
}

// Deleted is the deleted project with this id that actor's address or a persona
// they hold could open, and project.ErrNotFound for anyone else and for one that
// never was.
func (s *Store) Deleted(ctx context.Context, actor project.Actor, id string) (*Gone, error) {
	var g Gone
	err := s.db.QueryRowContext(ctx, `
		SELECT name, deleted_by, deleted_at FROM deleted_projects
		 WHERE id = $1 AND ($4 OR lower($2) = ANY(people) OR (personas && $3 AND NOT $5))`,
		id, actor.Email, pq.Array(actor.Personas), actor.Admin, actor.External).Scan(&g.Name, &g.By, &g.At)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, project.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read a deleted project: %w", err)
	}
	return &g, nil
}

// HasChildren reports whether id has a child project.
func (s *Store) HasChildren(ctx context.Context, id string) (bool, error) {
	var yes bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM projects WHERE parent_id = $1)`, id).Scan(&yes); err != nil {
		return false, fmt.Errorf("read children: %w", err)
	}
	return yes, nil
}

// Children is every project whose parent is one of ids, by name.
func (s *Store) Children(ctx context.Context, ids []string) ([]project.Project, error) {
	return s.queryProjects(ctx, `SELECT `+projectColumns+` FROM projects WHERE parent_id = ANY($1) ORDER BY lower(name), id`, pq.Array(ids))
}

// Members is the team of each project named.
func (s *Store) Members(ctx context.Context, ids []string) (map[string][]project.Member, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT project_id, email, persona, role, added_by, added_at FROM project_members
		 WHERE project_id = ANY($1) ORDER BY project_id, role = 'lead' DESC, role = 'member' DESC, lower(email), persona`, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("read team: %w", err)
	}
	defer rows.Close() //nolint:errcheck // read-only
	out := map[string][]project.Member{}
	for rows.Next() {
		var m project.Member
		if err := rows.Scan(&m.ProjectID, &m.Email, &m.Persona, &m.Role, &m.AddedBy, &m.AddedAt); err != nil {
			return nil, fmt.Errorf("read member: %w", err)
		}
		out[m.ProjectID] = append(out[m.ProjectID], m)
	}
	return out, rows.Err() //nolint:wrapcheck // the read's own error
}

// SetMembers adds lines to a team or changes their roles, in one transaction.
func (s *Store) SetMembers(ctx context.Context, ms []project.Member) ([]time.Time, error) {
	added := make([]time.Time, len(ms))
	err := s.onTeamOf(ctx, ms[0].ProjectID, func(tx *sql.Tx) ([]projectevent.Event, error) {
		events := []projectevent.Event{}
		for i, m := range ms {
			at, e, err := setMember(ctx, tx, m)
			if err != nil {
				return nil, err
			}
			added[i] = at
			if e != nil {
				events = append(events, *e)
			}
		}
		return events, nil
	})
	return added, err
}

// onTeamOf runs one change of a project's own team, and refuses it when it leaves
// a project that named a Lead without one. The project's row makes two changes
// of one team wait for each other.
func (s *Store) onTeamOf(ctx context.Context, id string, do func(tx *sql.Tx) ([]projectevent.Event, error)) error {
	return s.change(ctx, func(tx *sql.Tx) ([]projectevent.Event, error) {
		var name string
		err := tx.QueryRowContext(ctx, `SELECT name FROM projects WHERE id = $1 FOR NO KEY UPDATE`, id).Scan(&name)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, project.ErrNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("hold the team: %w", err)
		}
		was, err := aLead(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		events, err := do(tx)
		if err != nil || was == "" {
			return events, err
		}
		is, err := aLead(ctx, tx, id)
		if err == nil && is == "" {
			return nil, project.LastLead(was, name)
		}
		return events, err
	})
}

// aLead is the address of a Lead the project's own team names, "" for none.
func aLead(ctx context.Context, tx *sql.Tx, id string) (email string, err error) {
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MIN(email), '') FROM project_members WHERE project_id = $1 AND role = 'lead' AND email <> ''`, id).
		Scan(&email); err != nil {
		return "", fmt.Errorf("read the Leads: %w", err)
	}
	return email, nil
}

// setMember writes one line and is its event, nil when nothing changed.
func setMember(ctx context.Context, tx *sql.Tx, m project.Member) (time.Time, *projectevent.Event, error) {
	m.Email = strings.ToLower(m.Email)
	var added time.Time
	// The role held is read and changed in one statement's snapshot: prior
	// is the row before the upsert, none for a new member.
	var prior sql.NullString
	if err := tx.QueryRowContext(ctx, `
		WITH prior AS (SELECT role FROM project_members WHERE project_id = $1 AND email = $2 AND persona = $3)
		INSERT INTO project_members (project_id, email, persona, role, added_by) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (project_id, email, persona) DO UPDATE SET role = EXCLUDED.role
		RETURNING added_at, (SELECT role FROM prior)`,
		m.ProjectID, m.Email, m.Persona, m.Role, m.AddedBy).Scan(&added, &prior); err != nil {
		return added, nil, fmt.Errorf("record member: %w", err)
	}
	e := onTeam(m.ProjectID, m.Email, m.Persona)
	e.Actor, e.From, e.To = m.AddedBy, prior.String, m.Role
	switch {
	case !prior.Valid:
		e.Action = projectevent.MemberAdded
	case prior.String != m.Role:
		e.Action = projectevent.RoleChanged
	default:
		return added, nil, nil
	}
	return added, &e, nil
}

// onTeam is an event about a person or a persona on a project's team.
func onTeam(projectID, email, persona string) projectevent.Event {
	if email != "" {
		return projectevent.Event{Project: projectID, SubjectKind: projectevent.SubjectPerson, SubjectID: strings.ToLower(email)}
	}
	return projectevent.Event{Project: projectID, SubjectKind: projectevent.SubjectPersona, SubjectID: persona}
}

// RemoveMember removes a person or persona from a project's own team for by.
func (s *Store) RemoveMember(ctx context.Context, projectID, email, persona, by string) (bool, error) {
	removed := false
	err := s.onTeamOf(ctx, projectID, func(tx *sql.Tx) ([]projectevent.Event, error) {
		e := onTeam(projectID, email, persona)
		e.Action, e.Actor = projectevent.MemberGone, by
		err := tx.QueryRowContext(ctx, `
			DELETE FROM project_members WHERE project_id = $1 AND lower(email) = lower($2) AND persona = $3 RETURNING role`,
			projectID, email, persona).Scan(&e.From)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("remove member: %w", err)
		}
		removed = true
		return []projectevent.Event{e}, nil
	})
	return removed && err == nil, err
}

// Links is every item linked to the named projects.
func (s *Store) Links(ctx context.Context, projectIDs []string) ([]project.Link, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT project_id, kind, item_id, linked_by, linked_at FROM project_links
		 WHERE project_id = ANY($1) ORDER BY kind, item_id`, pq.Array(projectIDs))
	if err != nil {
		return nil, fmt.Errorf("read links: %w", err)
	}
	defer rows.Close() //nolint:errcheck // read-only
	out := []project.Link{}
	for rows.Next() {
		var l project.Link
		if err := rows.Scan(&l.ProjectID, &l.Kind, &l.ItemID, &l.LinkedBy, &l.LinkedAt); err != nil {
			return nil, fmt.Errorf("read link: %w", err)
		}
		out = append(out, l)
	}
	return out, rows.Err() //nolint:wrapcheck // the read's own error
}

// ProjectsOf is the projects an item is linked to.
func (s *Store) ProjectsOf(ctx context.Context, kind, itemID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT project_id FROM project_links WHERE kind = $1 AND item_id = $2 ORDER BY project_id`, kind, itemID)
	if err != nil {
		return nil, fmt.Errorf("read item projects: %w", err)
	}
	defer rows.Close() //nolint:errcheck // read-only
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("read item project: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err() //nolint:wrapcheck // the read's own error
}

// ProjectsOfItems is the projects each of several items of one kind is
// linked to, in one read (#2990).
func (s *Store) ProjectsOfItems(ctx context.Context, kind string, itemIDs []string) (map[string][]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT item_id, project_id FROM project_links WHERE kind = $1 AND item_id = ANY($2) ORDER BY item_id, project_id`, kind, pq.Array(itemIDs))
	if err != nil {
		return nil, fmt.Errorf("read items' projects: %w", err)
	}
	defer rows.Close() //nolint:errcheck // read-only
	out := map[string][]string{}
	for rows.Next() {
		var item, id string
		if err := rows.Scan(&item, &id); err != nil {
			return nil, fmt.Errorf("read an item's project: %w", err)
		}
		out[item] = append(out[item], id)
	}
	return out, rows.Err() //nolint:wrapcheck // the read's own error
}

// AddLink links an item; linking it again changes nothing.
func (s *Store) AddLink(ctx context.Context, l project.Link) error {
	_, err := s.onLink(ctx, l, projectevent.Linked, l.LinkedBy, func(tx *sql.Tx) (sql.Result, error) {
		return tx.ExecContext(ctx, `
			INSERT INTO project_links (project_id, kind, item_id, linked_by) VALUES ($1, $2, $3, $4)
			ON CONFLICT (project_id, kind, item_id) DO NOTHING`, l.ProjectID, l.Kind, l.ItemID, l.LinkedBy)
	})
	return err
}

// RemoveLink unlinks l's item for by, reporting whether it was linked.
func (s *Store) RemoveLink(ctx context.Context, l project.Link, by string) (bool, error) {
	return s.onLink(ctx, l, projectevent.Unlinked, by, func(tx *sql.Tx) (sql.Result, error) {
		return tx.ExecContext(ctx, `DELETE FROM project_links WHERE project_id = $1 AND kind = $2 AND item_id = $3`, l.ProjectID, l.Kind, l.ItemID)
	})
}

// onLink runs one change to a link and records it when it changed a row.
func (s *Store) onLink(ctx context.Context, l project.Link, action, by string, do func(tx *sql.Tx) (sql.Result, error)) (changed bool, err error) {
	err = s.change(ctx, func(tx *sql.Tx) ([]projectevent.Event, error) {
		res, err := do(tx)
		if err != nil {
			return nil, fmt.Errorf("record link: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, nil
		}
		changed = true
		return []projectevent.Event{{Project: l.ProjectID, Action: action, Actor: by, SubjectKind: l.Kind, SubjectID: l.ItemID}}, nil
	})
	return changed && err == nil, err
}

// Relations is every relation naming id.
func (s *Store) Relations(ctx context.Context, id string) ([]project.Relation, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT project_a, project_b, label, label_other, created_by FROM project_relations WHERE project_a = $1 OR project_b = $1`, id)
	if err != nil {
		return nil, fmt.Errorf("read related projects: %w", err)
	}
	defer rows.Close() //nolint:errcheck // read-only
	out := []project.Relation{}
	for rows.Next() {
		var r project.Relation
		if err := rows.Scan(&r.A, &r.B, &r.Label, &r.LabelOther, &r.CreatedBy); err != nil {
			return nil, fmt.Errorf("read related project: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err() //nolint:wrapcheck // the read's own error
}

// Relate records a relation, or changes its label.
func (s *Store) Relate(ctx context.Context, r project.Relation) error {
	a, b := ordered(r.A, r.B)
	if a != r.A && r.LabelOther != "" {
		r.Label, r.LabelOther = r.LabelOther, r.Label
	}
	return s.change(ctx, func(tx *sql.Tx) ([]projectevent.Event, error) {
		// xmax is 0 on a row this statement inserted.
		var added bool
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO project_relations (project_a, project_b, label, label_other, created_by) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (project_a, project_b) DO UPDATE SET label = EXCLUDED.label, label_other = EXCLUDED.label_other RETURNING xmax = 0`,
			a, b, r.Label, r.LabelOther, r.CreatedBy).Scan(&added); err != nil {
			return nil, fmt.Errorf("record related project: %w", err)
		}
		if !added {
			return nil, nil
		}
		return onBoth(projectevent.Related, r.A, r.B, r.CreatedBy), nil
	})
}

// Unrelate removes a relation for by.
func (s *Store) Unrelate(ctx context.Context, x, y, by string) error {
	a, b := ordered(x, y)
	return s.change(ctx, func(tx *sql.Tx) ([]projectevent.Event, error) {
		res, err := tx.ExecContext(ctx, `DELETE FROM project_relations WHERE project_a = $1 AND project_b = $2`, a, b)
		if err != nil {
			return nil, fmt.Errorf("remove related project: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, nil
		}
		return onBoth(projectevent.Unrelated, x, y, by), nil
	})
}

// ordered is a relation's two projects as it is stored.
func ordered(x, y string) (a, b string) {
	if y < x {
		return y, x
	}
	return x, y
}

// onBoth is a relation's event in each of its two projects, naming the other.
func onBoth(action, x, y, by string) []projectevent.Event {
	return []projectevent.Event{
		{Project: x, Action: action, Actor: by, SubjectKind: projectevent.SubjectProject, SubjectID: y},
		{Project: y, Action: action, Actor: by, SubjectKind: projectevent.SubjectProject, SubjectID: x},
	}
}
