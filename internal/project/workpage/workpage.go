// Package workpage writes the knowledge pages that epics and work items are
// (#3259): the page, each version of its text and its place in the project.
package workpage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/producedby"
)

// ErrNoPage is a page that is not there to save text to.
var ErrNoPage = errors.New("the work page does not exist")

// Page is a new epic's or work item's page.
type Page struct {
	ID, Project, Title, Body, Epic string
	Number                         int
}

// Pages is new pages of one kind, by one person, each carrying the attribute
// group of its kind.
type Pages struct {
	Kind, Group, By string
	Perpetual       bool
	List            []Page
}

// Insert writes the pages, their first versions, their places in project_work
// and the built-in group they carry: a statement each, however many pages.
func Insert(ctx context.Context, tx *sql.Tx, p Pages) error {
	n := len(p.List)
	ids, projects, titles, bodies := make([]string, n), make([]string, n), make([]string, n), make([]string, n)
	epics, versions, numbers := make([]string, n), make([]string, n), make([]int64, n)
	for i, x := range p.List {
		ids[i], projects[i], titles[i], bodies[i], epics[i], numbers[i] = x.ID, x.Project, x.Title, x.Body, x.Epic, int64(x.Number)
		versions[i] = "kpv_" + uuid.NewString()
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO portal_knowledge_pages (id, title, summary, body, created_by, created_email, updated_by, current_version, project_id, work_kind)
		SELECT n.id, n.title, '', n.body, $5, $5, $5, 1, n.project, $6
		  FROM unnest($1::text[], $2::text[], $3::text[], $4::text[]) AS n(id, title, body, project)`,
		pq.Array(ids), pq.Array(titles), pq.Array(bodies), pq.Array(projects), p.By, p.Kind); err != nil {
		return fmt.Errorf("write work page: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO portal_knowledge_page_versions (id, page_id, version, title, summary, body, tags, created_by, change_summary, by_agent)
		SELECT n.id, n.page, 1, n.title, '', n.body, '[]'::jsonb, $5, 'Created', $6
		  FROM unnest($1::text[], $2::text[], $3::text[], $4::text[]) AS n(id, page, title, body)`,
		pq.Array(versions), pq.Array(ids), pq.Array(titles), pq.Array(bodies), p.By, producedby.ByAgent(ctx)); err != nil {
		return fmt.Errorf("write work version: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO project_work (page_id, project_id, kind, number, epic_id, perpetual, created_by, rank)
		SELECT n.id, n.project, $5, n.number, NULLIF(n.epic, ''), $6, $7,
		       COALESCE(m.top, 0) + ROW_NUMBER() OVER (PARTITION BY n.project ORDER BY n.number)
		  FROM unnest($1::text[], $2::text[], $3::int[], $4::text[]) AS n(id, project, number, epic)
		  LEFT JOIN (SELECT project_id, MAX(rank) AS top FROM project_work WHERE project_id = ANY($2) GROUP BY project_id) m
		    ON m.project_id = n.project`,
		pq.Array(ids), pq.Array(projects), pq.Array(numbers), pq.Array(epics), p.Kind, p.Perpetual, p.By); err != nil {
		return fmt.Errorf("place work: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO item_attribute_groups (item_kind, item_id, group_id, added_by)
		SELECT 'knowledge_page', id, $2, $3 FROM unnest($1::text[]) AS id
		ON CONFLICT DO NOTHING`, pq.Array(ids), p.Group, p.By); err != nil {
		return fmt.Errorf("add work group: %w", err)
	}
	return nil
}

// Edit is the page a write changes and who changes it.
type Edit struct{ Page, By string }

// pageText is one version of a page's text and what changed it.
type pageText struct{ title, body, summary string }

// version records version n of a page's text.
func version(ctx context.Context, tx *sql.Tx, w Edit, n int, t pageText) error {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO portal_knowledge_page_versions (id, page_id, version, title, summary, body, tags, created_by, change_summary, by_agent)
		VALUES ($1, $2, $3, $4, '', $5, '[]'::jsonb, $6, $7, $8)`,
		"kpv_"+uuid.NewString(), w.Page, n, t.title, t.body, w.By, t.summary, producedby.ByAgent(ctx)); err != nil {
		return fmt.Errorf("write work version: %w", err)
	}
	return nil
}

// Retext saves a page's new title, text or both as its next page version;
// nil keeps what the row holds, so a change naming only the title never puts
// back text read before another change saved it. The caller guards it with the
// item's own version.
func Retext(ctx context.Context, tx *sql.Tx, w Edit, newTitle, newBody *string) error {
	var (
		n           int
		title, body string
	)
	err := tx.QueryRowContext(ctx, `
		UPDATE portal_knowledge_pages SET title = COALESCE($2, title), body = COALESCE($3, body),
		       current_version = current_version + 1, updated_by = $4, updated_at = NOW()
		 WHERE id = $1 AND deleted_at IS NULL
		RETURNING current_version, title, body`, w.Page, newTitle, newBody, w.By).Scan(&n, &title, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoPage
	}
	if err != nil {
		return fmt.Errorf("save work text: %w", err)
	}
	return version(ctx, tx, w, n, pageText{title: title, body: body, summary: "Edited"})
}
