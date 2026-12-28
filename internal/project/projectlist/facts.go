package projectlist

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

// Fact is what a project's list row shows that the project itself does not
// hold: its place, the key of its work items, and its open and late work.
type Fact struct {
	Parent     string
	Key        string
	Open, Late int
}

const factsQuery = `
	WITH RECURSIVE up(id, parent_id, depth) AS (
		SELECT id, parent_id, 0 FROM projects WHERE id = ANY($1)
		UNION
		SELECT p.id, p.parent_id, up.depth + 1 FROM projects p JOIN up ON p.id = up.parent_id WHERE up.depth < 16),
	places AS (SELECT DISTINCT id FROM up)
	SELECT p.id, COALESCE(p.parent_id, ''), p.work_key, COALESCE(n.open, 0), COALESCE(n.late, 0)
	  FROM projects p JOIN places ON places.id = p.id
	  LEFT JOIN (%s) n ON n.project_id = p.id`

// workCounts is the open work items of the projects in $1 and how many of them
// were due before $2.
func workCounts() string {
	return `SELECT w.project_id, COUNT(*) AS open, COUNT(*) FILTER (WHERE due.text_value <> '' AND due.text_value < $2) AS late
	   FROM project_work w
	   JOIN portal_knowledge_pages pg ON pg.id = w.page_id AND pg.deleted_at IS NULL` +
		worksql.Value("st", "w.page_id", worksql.State) + worksql.Value("due", "w.page_id", worksql.Due) + `
	  WHERE w.kind = 'work_item' AND w.project_id = ANY($1) AND w.archived_at IS NULL
	    AND COALESCE(st.text_value, '') <> '` + worksql.Closed + `'
	  GROUP BY w.project_id`
}

func factsSQL() string { return fmt.Sprintf(factsQuery, workCounts()) }

// Facts reads the facts of projects and of every project above them, whose
// work is not counted. today is a day such as 2026-12-24.
func Facts(ctx context.Context, db *sql.DB, ids []string, today string) (map[string]Fact, error) {
	rows, err := db.QueryContext(ctx, factsSQL(), pq.Array(ids), today)
	if err != nil {
		return nil, fmt.Errorf("read the work of projects: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]Fact{}
	for rows.Next() {
		var id string
		var f Fact
		if err := rows.Scan(&id, &f.Parent, &f.Key, &f.Open, &f.Late); err != nil {
			return nil, fmt.Errorf("read the work of a project: %w", err)
		}
		out[id] = f
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the work of projects: %w", err)
	}
	return out, nil
}

const openedQuery = `SELECT target_id, last_opened_at FROM portal_opens WHERE user_id = $1 AND target_type = 'project'`

// Opened is when the person with this key (library.UserKey) last opened each
// project, those they can no longer open among them: it orders rows that are
// already theirs to see (#3663).
func Opened(ctx context.Context, db *sql.DB, userKey string) (map[string]time.Time, error) {
	rows, err := db.QueryContext(ctx, openedQuery, userKey)
	if err != nil {
		return nil, fmt.Errorf("read the opened projects: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]time.Time{}
	for rows.Next() {
		var id string
		var at time.Time
		if err := rows.Scan(&id, &at); err != nil {
			return nil, fmt.Errorf("read an opened project: %w", err)
		}
		out[id] = at
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the opened projects: %w", err)
	}
	return out, nil
}
