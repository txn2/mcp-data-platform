package projectpages

import (
	"context"
	"fmt"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/project/workref"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// maxAbove ends a walk up the pages above one, should two stand under each
// other.
const maxAbove = 20

// sectionsSQL is the pages above each of ids that the caller of ctx may read,
// the top one first.
func sectionsSQL(ctx context.Context, ids []string) (stmt string, args []any, err error) {
	may, bound := "TRUE", []any{pq.Array(ids), maxAbove}
	if readable := knowledgepage.ReadableJoined(ctx, "a.id"); readable != nil {
		var with []any
		if may, with, err = readable.ToSql(); err != nil {
			return "", nil, fmt.Errorf(listing, err)
		}
		bound = append(bound, with...)
	}
	stmt, err = sq.Dollar.ReplacePlaceholders(`
		WITH RECURSIVE up AS (
			SELECT p.id AS page, p.parent_page_id AS above, 1 AS n FROM portal_knowledge_pages p WHERE p.id = ANY(?::text[])
			UNION ALL
			SELECT up.page, p.parent_page_id, up.n + 1 FROM up JOIN portal_knowledge_pages p ON p.id = up.above AND p.deleted_at IS NULL WHERE up.n < ?)
		SELECT up.page, a.id, a.title FROM up JOIN portal_knowledge_pages a ON a.id = up.above AND a.deleted_at IS NULL
		 WHERE ` + may + ` ORDER BY up.page, up.n DESC`)
	if err != nil {
		return "", nil, fmt.Errorf(listing, err)
	}
	return stmt, bound, nil
}

// sections is where in Knowledge each of ids stands (#3323): the pages above it.
func (s *Service) sections(ctx context.Context, ids []string) (map[string][]Above, error) {
	stmt, args, err := sectionsSQL(ctx, ids)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, stmt, args...)
	if err != nil {
		return nil, fmt.Errorf(listing, err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]Above{}
	for rows.Next() {
		var page string
		var a Above
		if err := rows.Scan(&page, &a.ID, &a.Title); err != nil {
			return nil, fmt.Errorf(listing, err)
		}
		out[page] = append(out[page], a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(listing, err)
	}
	return out, nil
}

// User is a work item or an epic whose text names a page.
type User struct {
	ID        string `json:"id" example:"kp_ddcc"`
	Reference string `json:"reference" example:"OPS-41"`
	Title     string `json:"title" example:"Order the tills"`
}

// maxUsers is the most work items one page names, the newest first.
const maxUsers = 50

// usedBy is the work of the project whose text names page (#3323). Whoever
// opens the project reads its work.
func (s *Service) usedBy(ctx context.Context, id, page string) ([]User, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT p.id, p.title, pr.work_key, w.number
		  FROM project_work w JOIN portal_knowledge_pages p ON p.id = w.page_id AND p.deleted_at IS NULL JOIN projects pr ON pr.id = w.project_id
		 WHERE w.project_id = $1 AND strpos(p.body, $2) > 0 ORDER BY w.number DESC LIMIT $3`, id, page, maxUsers)
	if err != nil {
		return nil, fmt.Errorf("read what uses a page: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []User{}
	for rows.Next() {
		var u User
		var key string
		var number int
		if err := rows.Scan(&u.ID, &u.Title, &key, &number); err != nil {
			return nil, fmt.Errorf("read what uses a page: %w", err)
		}
		u.Reference = workref.New(key, number)
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read what uses a page: %w", err)
	}
	return out, nil
}
