package project

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"
)

// Store is the PostgreSQL store of projects.
type Store struct{ db *sql.DB }

// NewStore returns the store over db.
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

const projectColumns = `id, name, description, status, COALESCE(parent_id, ''), brief_page_id, created_by, created_at, updated_at, page_order, pinned_page_id`

func scanProject(row interface{ Scan(...any) error }) (*Project, error) {
	var p Project
	var order pq.StringArray
	if err := row.Scan(&p.ID, &p.Name, &p.Description, &p.Status, &p.ParentID, &p.BriefPageID, &p.CreatedBy, &p.CreatedAt, &p.UpdatedAt,
		&order, &p.PinnedPage); err != nil {
		return nil, err //nolint:wrapcheck // each caller says what it read
	}
	p.PageOrder = []string(order)
	if p.PageOrder == nil {
		p.PageOrder = []string{}
	}
	return &p, nil
}

func (s *Store) queryProjects(ctx context.Context, q string, args ...any) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("read projects: %w", err)
	}
	defer rows.Close() //nolint:errcheck // read-only
	out := []Project{}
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
func (s *Store) Insert(ctx context.Context, p *Project, first Member) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // committed below
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO projects (id, name, description, status, parent_id, brief_page_id, created_by)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7) RETURNING created_at, updated_at`,
		p.ID, p.Name, p.Description, p.Status, p.ParentID, p.BriefPageID, p.CreatedBy).Scan(&p.CreatedAt, &p.UpdatedAt); err != nil {
		return fmt.Errorf("record project: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO project_members (project_id, email, persona, role, added_by) VALUES ($1, $2, $3, $4, $5)`,
		p.ID, first.Email, first.Persona, first.Role, first.AddedBy); err != nil {
		return fmt.Errorf("record first member: %w", err)
	}
	return tx.Commit() //nolint:wrapcheck // the commit's own error
}

// Get is one project, ErrNotFound for none.
func (s *Store) Get(ctx context.Context, id string) (*Project, error) {
	p, err := scanProject(s.db.QueryRowContext(ctx, `SELECT `+projectColumns+` FROM projects WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read project: %w", err)
	}
	return p, nil
}

// Chain is id and its ancestors, nearest first.
func (s *Store) Chain(ctx context.Context, id string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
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
func (s *Store) Height(ctx context.Context, id string) (int, error) {
	var h int
	err := s.db.QueryRowContext(ctx, `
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
func (s *Store) Visible(ctx context.Context, email string, personas []string) ([]Project, error) {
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
func (s *Store) All(ctx context.Context) ([]Project, error) {
	return s.queryProjects(ctx, `SELECT `+projectColumns+` FROM projects ORDER BY lower(name), id`)
}

// Update writes p's name, description, status and parent.
func (s *Store) Update(ctx context.Context, p *Project) error {
	err := s.db.QueryRowContext(ctx, `
		UPDATE projects SET name = $2, description = $3, status = $4, parent_id = NULLIF($5, ''), updated_at = NOW()
		 WHERE id = $1 RETURNING updated_at`, p.ID, p.Name, p.Description, p.Status, p.ParentID).Scan(&p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("update project: %w", err)
	}
	return nil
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
		return ErrNotFound
	}
	return nil
}

// SetBrief records the knowledge page that is p's brief.
func (s *Store) SetBrief(ctx context.Context, id, pageID string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE projects SET brief_page_id = $2 WHERE id = $1`, id, pageID); err != nil {
		return fmt.Errorf("record brief: %w", err)
	}
	return nil
}

// Delete removes a project, its team, values, links and relations, and marks
// its knowledge pages deleted, in one transaction. A project with children is
// refused by the parent key.
func (s *Store) Delete(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // committed below
	if _, err := tx.ExecContext(ctx, `
		UPDATE portal_knowledge_pages SET deleted_at = NOW() WHERE project_id = $1 AND deleted_at IS NULL`, id); err != nil {
		return fmt.Errorf("delete project pages: %w", err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM projects WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete project: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit() //nolint:wrapcheck // the commit's own error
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
func (s *Store) Children(ctx context.Context, ids []string) ([]Project, error) {
	return s.queryProjects(ctx, `SELECT `+projectColumns+` FROM projects WHERE parent_id = ANY($1) ORDER BY lower(name), id`, pq.Array(ids))
}

// Members is the team of each project named.
func (s *Store) Members(ctx context.Context, ids []string) (map[string][]Member, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT project_id, email, persona, role, added_by, added_at FROM project_members
		 WHERE project_id = ANY($1) ORDER BY project_id, role = 'lead' DESC, role = 'member' DESC, lower(email), persona`, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("read team: %w", err)
	}
	defer rows.Close() //nolint:errcheck // read-only
	out := map[string][]Member{}
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.ProjectID, &m.Email, &m.Persona, &m.Role, &m.AddedBy, &m.AddedAt); err != nil {
			return nil, fmt.Errorf("read member: %w", err)
		}
		out[m.ProjectID] = append(out[m.ProjectID], m)
	}
	return out, rows.Err() //nolint:wrapcheck // the read's own error
}

// SetMember adds m or changes their role.
func (s *Store) SetMember(ctx context.Context, m Member) (time.Time, error) {
	var added time.Time
	if err := s.db.QueryRowContext(ctx, `
		INSERT INTO project_members (project_id, email, persona, role, added_by) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (project_id, email, persona) DO UPDATE SET role = EXCLUDED.role
		RETURNING added_at`,
		m.ProjectID, strings.ToLower(m.Email), m.Persona, m.Role, m.AddedBy).Scan(&added); err != nil {
		return time.Time{}, fmt.Errorf("record member: %w", err)
	}
	return added, nil
}

// RemoveMember removes a person or persona from a project's own team.
func (s *Store) RemoveMember(ctx context.Context, projectID, email, persona string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `
		DELETE FROM project_members WHERE project_id = $1 AND lower(email) = lower($2) AND persona = $3`, projectID, email, persona)
	if err != nil {
		return false, fmt.Errorf("remove member: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// Fields is every field definition, in order.
func (s *Store) Fields(ctx context.Context) ([]Field, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, label, type, required, visibility, help, options, position, show_in_lists, created_at, updated_at
		  FROM project_fields ORDER BY position, lower(label), id`)
	if err != nil {
		return nil, fmt.Errorf("read fields: %w", err)
	}
	defer rows.Close() //nolint:errcheck // read-only
	out := []Field{}
	for rows.Next() {
		var f Field
		var opts []byte
		if err := rows.Scan(&f.ID, &f.Label, &f.Type, &f.Required, &f.Visibility, &f.Help, &opts, &f.Position, &f.ShowInLists, &f.CreatedAt, &f.UpdatedAt); err != nil {
			return nil, fmt.Errorf("read field: %w", err)
		}
		f.Options = []string{}
		if err := json.Unmarshal(opts, &f.Options); err != nil {
			return nil, fmt.Errorf("read field options: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err() //nolint:wrapcheck // the read's own error
}

// SaveField adds or changes a field definition.
func (s *Store) SaveField(ctx context.Context, f *Field, by string) error {
	opts, err := json.Marshal(f.Options)
	if err != nil {
		return fmt.Errorf("encode options: %w", err)
	}
	err = s.db.QueryRowContext(ctx, `
		INSERT INTO project_fields (id, label, type, required, visibility, help, options, position, created_by, show_in_lists)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (id) DO UPDATE SET label = EXCLUDED.label, type = EXCLUDED.type, required = EXCLUDED.required,
		    visibility = EXCLUDED.visibility, help = EXCLUDED.help, options = EXCLUDED.options, position = EXCLUDED.position,
		    show_in_lists = EXCLUDED.show_in_lists, updated_at = NOW()
		RETURNING created_at, updated_at`,
		f.ID, f.Label, f.Type, f.Required, f.Visibility, f.Help, opts, f.Position, by, f.ShowInLists).Scan(&f.CreatedAt, &f.UpdatedAt)
	if err != nil {
		return fmt.Errorf("save project field: %w", err)
	}
	return nil
}

// DeleteField removes a field and its values.
func (s *Store) DeleteField(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM project_fields WHERE id = $1`, id); err != nil {
		return fmt.Errorf("delete field: %w", err)
	}
	return nil
}

// FieldUses is how many projects hold a value for the field, and how many
// hold value when it is not "".
func (s *Store) FieldUses(ctx context.Context, fieldID, value string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM project_field_values WHERE field_id = $1 AND ($2 = '' OR value = $2)`, fieldID, value).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("read field uses: %w", err)
	}
	return n, nil
}

// FieldUseCounts is how many projects hold a value for each field, by field
// id, in one grouped count (#3097). A cleared value is no row, so it is not
// counted.
func (s *Store) FieldUseCounts(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT field_id, COUNT(*) FROM project_field_values GROUP BY field_id`)
	if err != nil {
		return nil, fmt.Errorf("read field use counts: %w", err)
	}
	defer rows.Close() //nolint:errcheck // read-only
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, fmt.Errorf("read field use count: %w", err)
		}
		out[id] = n
	}
	return out, rows.Err() //nolint:wrapcheck // the read's own error
}

// Values is a project's field values, by field id.
func (s *Store) Values(ctx context.Context, projectID string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT field_id, value FROM project_field_values WHERE project_id = $1`, projectID)
	if err != nil {
		return nil, fmt.Errorf("read field values: %w", err)
	}
	defer rows.Close() //nolint:errcheck // read-only
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, fmt.Errorf("read field value: %w", err)
		}
		out[k] = v
	}
	return out, rows.Err() //nolint:wrapcheck // the read's own error
}

// SetValues writes the named values; an empty value clears the field.
func (s *Store) SetValues(ctx context.Context, projectID string, values map[string]string, by string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // committed below
	for field, v := range values {
		if v == "" {
			if _, err := tx.ExecContext(ctx, `DELETE FROM project_field_values WHERE project_id = $1 AND field_id = $2`, projectID, field); err != nil {
				return fmt.Errorf("clear field value: %w", err)
			}
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO project_field_values (project_id, field_id, value, updated_by) VALUES ($1, $2, $3, $4)
			ON CONFLICT (project_id, field_id) DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = NOW()`,
			projectID, field, v, by); err != nil {
			return fmt.Errorf("record field value: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE projects SET updated_at = NOW() WHERE id = $1`, projectID); err != nil {
		return fmt.Errorf("touch project: %w", err)
	}
	return tx.Commit() //nolint:wrapcheck // the commit's own error
}

// Links is every item linked to the named projects.
func (s *Store) Links(ctx context.Context, projectIDs []string) ([]Link, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT project_id, kind, item_id, linked_by, linked_at FROM project_links
		 WHERE project_id = ANY($1) ORDER BY kind, item_id`, pq.Array(projectIDs))
	if err != nil {
		return nil, fmt.Errorf("read links: %w", err)
	}
	defer rows.Close() //nolint:errcheck // read-only
	out := []Link{}
	for rows.Next() {
		var l Link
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
func (s *Store) AddLink(ctx context.Context, l Link) error {
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO project_links (project_id, kind, item_id, linked_by) VALUES ($1, $2, $3, $4)
		ON CONFLICT (project_id, kind, item_id) DO NOTHING`, l.ProjectID, l.Kind, l.ItemID, l.LinkedBy); err != nil {
		return fmt.Errorf("record link: %w", err)
	}
	return nil
}

// RemoveLink unlinks an item, reporting whether it was linked.
func (s *Store) RemoveLink(ctx context.Context, projectID, kind, itemID string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM project_links WHERE project_id = $1 AND kind = $2 AND item_id = $3`, projectID, kind, itemID)
	if err != nil {
		return false, fmt.Errorf("remove link: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// Relations is every relation naming id.
func (s *Store) Relations(ctx context.Context, id string) ([]Relation, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT project_a, project_b, label, created_by FROM project_relations WHERE project_a = $1 OR project_b = $1`, id)
	if err != nil {
		return nil, fmt.Errorf("read related projects: %w", err)
	}
	defer rows.Close() //nolint:errcheck // read-only
	out := []Relation{}
	for rows.Next() {
		var r Relation
		if err := rows.Scan(&r.A, &r.B, &r.Label, &r.CreatedBy); err != nil {
			return nil, fmt.Errorf("read related project: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err() //nolint:wrapcheck // the read's own error
}

// Relate records a relation, or changes its label.
func (s *Store) Relate(ctx context.Context, r Relation) error {
	a, b := r.A, r.B
	if b < a {
		a, b = b, a
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO project_relations (project_a, project_b, label, created_by) VALUES ($1, $2, $3, $4)
		ON CONFLICT (project_a, project_b) DO UPDATE SET label = EXCLUDED.label`, a, b, r.Label, r.CreatedBy); err != nil {
		return fmt.Errorf("record related project: %w", err)
	}
	return nil
}

// Unrelate removes a relation.
func (s *Store) Unrelate(ctx context.Context, x, y string) error {
	a, b := x, y
	if b < a {
		a, b = b, a
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM project_relations WHERE project_a = $1 AND project_b = $2`, a, b); err != nil {
		return fmt.Errorf("remove related project: %w", err)
	}
	return nil
}
