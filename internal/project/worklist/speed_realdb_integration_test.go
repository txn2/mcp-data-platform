//go:build integration

package worklist

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// manyWork is 300 projects, a third of them in another, with 20,000 work items
// of 80 people: a quarter closed, a third without a due date, each with a text,
// and one in ten with a discussion (#3709).
var manyWork = []string{
	`INSERT INTO users (email, first_name, last_name, source) SELECT 'p' || i || '@example.com', 'Person', 'Number ' || i, 'test' FROM generate_series(1, 80) i`,
	`INSERT INTO projects (id, name, created_by, parent_id) SELECT 'prj_' || i, 'Project ' || i, 'test', CASE WHEN i % 3 = 0 THEN 'prj_' || i - 1 END FROM generate_series(1, 300) i`,
	`INSERT INTO project_members (project_id, email, role, added_by) SELECT 'prj_' || i, 'p1@example.com', 'member', 'test' FROM generate_series(1, 300) i WHERE i % 3 <> 1`,
	`INSERT INTO portal_knowledge_pages (id, title, body, project_id, work_kind, created_by)
	 SELECT 'w' || i, 'Work item number ' || i, repeat('What to do about delivery ' || i || '. ', 20), 'prj_' || i % 300 + 1, 'work_item', 'test' FROM generate_series(1, 20000) i`,
	`INSERT INTO project_work (page_id, project_id, kind, number, epic_id, rank)
	 SELECT 'w' || i, 'prj_' || i % 300 + 1, 'work_item', i + 10, (SELECT e.page_id FROM project_work e WHERE e.project_id = 'prj_' || i % 300 + 1 AND e.kind = 'epic' LIMIT 1), i FROM generate_series(1, 20000) i`,
	`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value, set_at)
	 SELECT 's' || i, 'knowledge_page', 'w' || i, 'atr_work_state', (ARRAY['ato_work_backlog', 'ato_work_todo', 'ato_work_blocked', 'ato_work_closed'])[i % 4 + 1], NOW() - i % 60 * INTERVAL '1 day' FROM generate_series(1, 20000) i`,
	`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value)
	 SELECT 'a' || i, 'knowledge_page', 'w' || i, 'atr_work_assignee', 'p' || i % 81 || '@example.com' FROM generate_series(1, 20000) i WHERE i % 81 > 0`,
	`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value)
	 SELECT 'd' || i, 'knowledge_page', 'w' || i, 'atr_work_due', to_char(NOW() + (i % 90 - 30) * INTERVAL '1 day', 'YYYY-MM-DD') FROM generate_series(1, 20000) i WHERE i % 3 > 0`,
	`INSERT INTO portal_threads (id, kind, target_type, knowledge_page_id, author_id, author_email, title)
	 SELECT 't' || i, 'comment', 'knowledge_page', 'w' || i, 'p', 'p2@example.com', 'About the delivery' FROM generate_series(1, 20000, 10) i`,
	`INSERT INTO portal_thread_events (id, thread_id, event_type, author_id, author_email, body)
	 SELECT 'e' || i, 't' || i, 'comment', 'p', 'p2@example.com', 'The supplier answered ' || i FROM generate_series(1, 20000, 10) i`,
}

// TestTheWorkPageAnswersInTwoSeconds_RealDB (#3709): each view, with every
// project and with two thirds of them, on 300 projects and 20,000 items.
func TestTheWorkPageAnswersInTwoSeconds_RealDB(t *testing.T) {
	w := newWorld(t)
	for _, stmt := range manyWork {
		_, err := w.db.ExecContext(t.Context(), stmt)
		require.NoError(t, err)
	}
	for _, analyzed := range []bool{false, true} {
		if analyzed {
			_, err := w.db.ExecContext(t.Context(), "ANALYZE")
			require.NoError(t, err)
		}
		for who, actor := range map[string]project.Actor{
			"an administrator": {Email: "p2@example.com", Admin: true},
			"a member":         {Email: "p1@example.com"},
		} {
			for view, query := range map[string]string{
				"my work":           "f.person=me&f.state=backlog&f.state=todo&f.state=blocked&group=due&sort=due&per_page=100",
				"all work":          "f.state=backlog&f.state=todo&f.state=blocked&group=person&sort=due&per_page=100",
				"all, by project":   "f.state=blocked&f.state=closed&closed_in=14d&group=project&sort=-changed&per_page=100",
				"a search":          "q=supplier+delivery&f.state=todo&group=state&sort=due&per_page=100",
				"the summary":       "closed_in=14d",
				"a summary, search": "closed_in=14d&q=delivery",
			} {
				name := fmt.Sprintf("%s, %s, analyzed %t", view, who, analyzed)
				read := func() error { _, err := w.lists.List(t.Context(), actor, Scope{}, words(t, query)); return err }
				if strings.Contains(view, "summary") {
					read = func() error {
						if _, err := w.lists.Summarize(t.Context(), actor, Scope{}, person, words(t, query)); err != nil {
							return err
						}
						_, err := w.lists.Summarize(t.Context(), actor, Scope{}, byProject, words(t, query))
						return err
					}
				}
				testdb.Within(t, 2*time.Second, name, read)
			}
		}
	}
	w.explain(project.Actor{Email: "p2@example.com", Admin: true})
}

// explain logs how the database reads a page of all work and the summary, and
// that each value of an item is found by the index on the item.
func (w *world) explain(actor project.Actor) {
	w.t.Helper()
	a, err := w.lists.ask(w.t.Context(), actor, Scope{}, words(w.t, "sort=due&closed_in=14d"))
	require.NoError(w.t, err)
	require.NoError(w.t, a.group(person, now))
	page, err := a.Rows(a.req, "w.page_id")
	require.NoError(w.t, err)
	sum, err := a.counted(columns...)
	require.NoError(w.t, err)
	for name, stmt := range map[string]sq.SelectBuilder{"a page of all work": page, "the summary": sum} {
		var plan strings.Builder
		require.NoError(w.t, a.Read(w.t.Context(), w.db, stmt.Prefix("EXPLAIN (ANALYZE, COSTS OFF)"), func(rows *sql.Rows) error {
			var line string
			err := rows.Scan(&line)
			_, _ = plan.WriteString(line + "\n")
			return err
		}))
		w.t.Logf("%s\n%s", name, plan.String())
		assert.NotContains(w.t, plan.String(), "Seq Scan on item_attribute_values", name)
	}
}
