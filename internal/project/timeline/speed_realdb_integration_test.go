//go:build integration

package timeline

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// muchSaid is two years of a project with 1,000 work items, in it and in its
// sub-project: 20,000 comments in 5,000 discussions, 100,000 entries of a
// logbook with three values each, and 4,000 versions an automation saved of a
// file.
var muchSaid = []string{
	`INSERT INTO portal_knowledge_pages (id, title, project_id, work_kind) SELECT 'm' || n, 'Work item number ' || n, CASE n % 2 WHEN 0 THEN 'prj_website' ELSE 'prj_shop' END, 'work_item' FROM generate_series(1, 1000) n`,
	`INSERT INTO project_work (page_id, project_id, kind, number, epic_id) SELECT p.id, p.project_id, 'work_item', 100 + row_number() OVER (), (SELECT e.page_id FROM project_work e WHERE e.project_id = p.project_id AND e.kind = 'epic' LIMIT 1) FROM portal_knowledge_pages p WHERE p.id LIKE 'm%' AND p.title LIKE 'Work item number %'`,
	`INSERT INTO portal_threads (id, kind, target_type, knowledge_page_id, author_id, author_email) SELECT 'mt' || n, 'comment', 'knowledge_page', 'm' || n % 1000 + 1, 'p', 'mia@example.com' FROM generate_series(1, 5000) n`,
	`INSERT INTO portal_thread_events (id, thread_id, event_type, author_id, author_email, body, format, created_at)
	 SELECT 'mc' || n, 'mt' || n % 5000 + 1, 'comment', 'p', (ARRAY['mia', 'noor', 'dana'])[n % 3 + 1] || '@example.com', 'The supplier **answered** ' || n || '. ' || repeat('And so it goes on. ', 40), 'markdown', NOW() - n * INTERVAL '50 minutes' FROM generate_series(1, 20000) n`,
	`INSERT INTO project_log_entries (id, log_id, item_kind, item_id, person, day, note, recorded_by, created_at)
	 SELECT 'me' || n, (SELECT id FROM attribute_groups WHERE is_log AND label = 'Time'), 'work_item', 'm' || n % 1000 + 1, 'mia@example.com', CURRENT_DATE - n % 700, 'Note ' || n, 'mia@example.com', NOW() - n * INTERVAL '10 minutes' FROM generate_series(1, 100000) n`,
	`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, position, number_value, text_value)
	 SELECT 'mv' || a.key || n, 'log_entry', 'me' || n, a.id, 0, CASE a.key WHEN 'hours' THEN n % 480 + 1 END, CASE a.key WHEN 'kind' THEN (SELECT o.id FROM attribute_options o WHERE o.attribute_id = a.id LIMIT 1) ELSE '' END
	   FROM generate_series(1, 100000) n CROSS JOIN attributes a WHERE a.group_id = (SELECT id FROM attribute_groups WHERE is_log AND label = 'Time') AND a.key IN ('hours', 'kind')`,
	`INSERT INTO project_events (project_id, action, actor, by_agent, subject_kind, subject_id, from_value, to_value, created_at)
	 SELECT p.project_id, 'log_entry_added', 'mia@example.com', FALSE, 'log_entry', e.id, e.item_id, e.log_id, e.created_at FROM project_log_entries e JOIN portal_knowledge_pages p ON p.id = e.item_id WHERE e.id LIKE 'me%'`,
	`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub) VALUES ('mf', 'project', 'prj_website', '', 'stock.csv', 'stock.csv', '', 'text/csv', 1, 'k', 'mcp:resource:mf', 'u')`,
	`INSERT INTO resource_versions (resource_id, version, mime_type, size_bytes, s3_key, uploader_sub, by_agent, change_summary, created_at) SELECT 'mf', n, 'text/csv', 1, 'k', 'script:stock', TRUE, 'stock v1, run r' || n, NOW() - (4000 - n) * INTERVAL '1 hour' FROM generate_series(1, 4000) n`,
}

// TestTheTimelineAnswersInTwoSecondsRealDB (#3735): each read of the page and
// of the tool, on 20,000 comments and 100,000 entries.
func TestTheTimelineAnswersInTwoSecondsRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Time()
	w.Define(logdef.Input{Label: "Mood", EveryProject: true, Fields: []logdef.Field{logtest.Field("Mood", attribute.TypeText)}})
	w.Item(logtest.Website, "", "First")
	w.Item(logtest.Shop, "", "First")
	s := &Service{Projects: w.Projects, Histories: shared{}, DB: w.DB, Logs: w.Logs, Discussions: func(project.Actor) (bool, bool) { return true, false }}
	run(t, s, muchSaid...)
	for _, analyzed := range []bool{false, true} {
		if analyzed {
			run(t, s, "ANALYZE")
		}
		measure(t, s)
	}
	got, err := s.Lines(t.Context(), logtest.Mia, Ask{Project: logtest.Website, IncludeSubProjects: true, From: time.Now().AddDate(-3, 0, 0)})
	require.NoError(t, err)
	assert.Greater(t, got.Total, 120000)
}

// asks is what is asked of so much, and reads what the page reads for it.
func asks() map[string]Ask {
	return map[string]Ask{
		"all of it":           {},
		"30 days":             {From: time.Now().AddDate(0, 0, -30)},
		"the comments":        {What: []string{"work:comment"}, People: []string{logtest.Noor.Email}},
		"a search of all":     {Text: "supplier 777"},
		"a search of values":  {Text: "build 7h", What: []string{"work:log_add"}},
		"a search of 30 days": {Text: "answered goes", From: time.Now().AddDate(0, 0, -30)},
	}
}

func reads(ctx context.Context, s *Service, a Ask) map[string]func() error {
	return map[string]func() error{
		"lines":   func() error { _, err := s.Lines(ctx, logtest.Mia, a); return err },
		"table":   func() error { _, err := s.Table(ctx, logtest.Mia, a); return err },
		"filters": func() error { _, err := s.Offer(ctx, logtest.Mia, a); return err },
	}
}

// measure holds each of them, and what the tool reads, to two seconds.
func measure(t *testing.T, s *Service) {
	t.Helper()
	for name, a := range asks() {
		a.Project, a.IncludeSubProjects = logtest.Website, true
		for what, read := range reads(t.Context(), s, a) {
			testdb.Within(t, 2*time.Second, what+", "+name, read)
		}
	}
	testdb.Within(t, 2*time.Second, "the tool", func() error {
		_, err := s.List(t.Context(), logtest.Mia, Query{Project: logtest.Website, IncludeSubProjects: true, Limit: MaxLimit})
		return err
	})
}
