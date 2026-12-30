package attrstore

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/attribute"
)

// An epic and a work item are pages of a project (#3711). What the platform
// keeps of them is held by the page, as a knowledge page's, which is where the
// release before reads and writes it. The groups an administrator defines for
// them are held under their own kinds, and which ones they carry is their
// project's, not each item's: project_attribute_groups.

// ofPages leaves out the rows that put a group for knowledge pages on the page
// of an epic or a work item: a request to the release before could make one.
// row is the table's alias and group its group. The rows are kept.
func ofPages(row, group string) string {
	return ` NOT (` + row + `.item_kind = 'knowledge_page'
	        AND EXISTS (SELECT 1 FROM portal_knowledge_pages wp WHERE wp.id = ` + row + `.item_id AND wp.work_kind IS NOT NULL)
	        AND NOT EXISTS (SELECT 1 FROM attribute_groups bg WHERE bg.id = ` + group + ` AND bg.builtin))`
}

// groupOfValue is the group of a row of item_attribute_values named v.
const groupOfValue = `(SELECT va.group_id FROM attributes va WHERE va.id = v.attribute_id)`

// A statement about which groups are on reads chosen: for each project it begins
// from, as the project's id, its id again and 0, the closest choice at it or
// above it of each group and kind. It is ofEach, the projects, nearest and what
// it does with them.
const (
	ofEach = `
	WITH RECURSIVE up(project, at, depth) AS (
	    SELECT `
	nearest = `
	    UNION ALL
	    SELECT up.project, pr.parent_id, up.depth + 1 FROM up JOIN projects pr ON pr.id = up.at WHERE pr.parent_id IS NOT NULL AND up.depth < 10
	), chosen AS (
	    SELECT DISTINCT ON (up.project, c.group_id, c.item_kind) up.project, c.project_id, c.group_id, c.item_kind, c.is_on
	      FROM up JOIN project_attribute_groups c ON c.project_id = up.at
	     ORDER BY up.project, c.group_id, c.item_kind, up.depth
	)`

	oneProject   = `p.id, p.id, 0 FROM projects p WHERE p.id = $1`
	everyProject = `p.id, p.id, 0 FROM projects p`
	itsProjects  = `DISTINCT w.project_id, w.project_id, 0 FROM project_work w WHERE w.page_id = ANY($2)`

	// carriedByWork is the groups on the epics or work items in $2 of kind $1.
	carriedByWork = ofEach + itsProjects + nearest + `
	SELECT w.page_id, c.group_id FROM project_work w JOIN chosen c ON c.project = w.project_id AND c.item_kind = w.kind
	 WHERE w.kind = $1 AND w.page_id = ANY($2) AND c.is_on ORDER BY w.page_id, c.group_id`
	// onInSQL is the projects the group $1 is on in, by kind.
	onInSQL = ofEach + everyProject + nearest + `
	SELECT c.item_kind, c.project FROM chosen c WHERE c.group_id = $1 AND c.is_on ORDER BY c.item_kind, c.project`
	// workWithSQL is the epics or work items, $1, of the projects the group $2
	// is on in.
	workWithSQL = ofEach + everyProject + nearest + `
	SELECT w.page_id FROM project_work w JOIN chosen c ON c.project = w.project_id AND c.item_kind = w.kind
	 WHERE w.kind = $1 AND c.group_id = $2 AND c.is_on ORDER BY w.page_id`
	switchesSQL = ofEach + oneProject + nearest + `
	SELECT c.project_id, c.group_id, c.item_kind, c.is_on FROM chosen c ORDER BY c.group_id, c.item_kind`
	// turnSQL records a choice that differs from what the projects above have.
	turnSQL = ofEach + oneProject + nearest + `
	INSERT INTO project_attribute_groups (project_id, group_id, item_kind, is_on, set_by)
	SELECT $1, $2, $3, $4, $5
	 WHERE COALESCE((SELECT c.is_on FROM chosen c WHERE c.group_id = $2 AND c.item_kind = $3), FALSE) <> $4`
)

// Switches is the nearest choice of each group and kind for a project.
func (s *Store) Switches(ctx context.Context, project string) ([]attribute.Switch, error) {
	out := []attribute.Switch{}
	err := s.each(ctx, "the attribute groups of a project's work", switchesSQL, func(scan scanner) error {
		var c attribute.Switch
		err := scan(&c.Project, &c.GroupID, &c.Kind, &c.On)
		out = append(out, c)
		return err
	}, project)
	return out, err
}

// Turn records a choice, or takes back the project's own when the ones above it
// say the same, so that it follows them again.
func (s *Store) Turn(ctx context.Context, to attribute.Switch, by string, then func(ctx context.Context, tx *sql.Tx) error) error {
	return s.within(ctx, func(tx *sql.Tx) error {
		if err := exec(ctx, tx, "take back the choice", `
			DELETE FROM project_attribute_groups WHERE project_id = $1 AND group_id = $2 AND item_kind = $3`, to.Project, to.GroupID, to.Kind); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, turnSQL, to.Project, to.GroupID, to.Kind, to.On, by); err != nil {
			return changing("turn an attribute group on or off", err)
		}
		if then == nil {
			return nil
		}
		return then(ctx, tx)
	})
}

// OnIn is the projects a group is turned on in, by kind.
func (s *Store) OnIn(ctx context.Context, groupID string) (map[string][]string, error) {
	return s.pairs(ctx, onInSQL, groupID)
}

// Work is the epics or the work items of the projects a group is turned on in,
// or of every project.
func (s *Store) Work(ctx context.Context, kind, groupID string) ([]string, error) {
	q, args := `SELECT page_id FROM project_work WHERE kind = $1 ORDER BY page_id`, []any{kind}
	if groupID != "" {
		q, args = workWithSQL, append(args, groupID)
	}
	out := []string{}
	err := s.each(ctx, "epics and work items", q, func(scan scanner) error {
		var id string
		err := scan(&id)
		out = append(out, id)
		return err
	}, args...)
	return out, err
}

// Carried is the ids of the groups each item carries: those added to it, and
// for an epic or a work item those its project has on.
func (s *Store) Carried(ctx context.Context, kind string, ids []string) (map[string][]string, error) {
	return s.pairs(ctx, carriedSQL(kind), kind, pq.Array(ids))
}

func carriedSQL(kind string) string {
	if isWork(kind) {
		return carriedByWork
	}
	return `SELECT g.item_id, g.group_id FROM item_attribute_groups g
	         WHERE g.item_kind = $1 AND g.item_id = ANY($2) AND` + ofPages("g", "g.group_id") + ` ORDER BY g.item_id, g.group_id`
}

func isWork(kind string) bool { return kind == attribute.KindEpic || kind == attribute.KindWorkItem }

// carriedNow is what one item carries, read inside the transaction of a change
// to it.
func carriedNow(ctx context.Context, tx *sql.Tx, kind, id string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, carriedSQL(kind), kind, pq.Array([]string{id}))
	if err != nil {
		return nil, fmt.Errorf("read the item's attribute groups: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []string{}
	err = everyRow(rows, "the item's attribute groups", func(scan scanner) error {
		var item, group string
		err := scan(&item, &group)
		out = append(out, group)
		return err
	})
	return out, err
}
