//go:build integration

package discussed

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// library opens each file for who it names, as the picture or paper it is.
type library map[string]struct{ who, kind string }

func (l library) Resolve(_ context.Context, a project.Actor, kind string, ids []string) (map[string]project.Item, error) {
	if a.Email == "" {
		return nil, errors.New("the library is down")
	}
	out := map[string]project.Item{}
	for _, id := range ids {
		if f, ok := l[id]; ok && kind == project.KindResource && f.who == a.Email {
			out[id] = project.Item{ID: id, Path: "/portal/resources/" + id, Facts: map[string]any{"type": f.kind}}
		}
	}
	return out, nil
}

// TestCommentsAreReadByTheirIDRealDB (#3735): how each begins as it was written, the
// words it holds, and its files for who opens them; a deleted one says nothing.
func TestCommentsAreReadByTheirIDRealDB(t *testing.T) {
	db, dsn := testdb.NewWithDSN(t)
	for _, q := range []string{
		`INSERT INTO portal_knowledge_pages (id, slug, title, body) VALUES ('kp_1', 'plan', 'Plan', 'x')`,
		`INSERT INTO portal_threads (id, kind, target_type, knowledge_page_id, author_id, author_email, status) VALUES ('th_1', 'comment', 'knowledge_page', 'kp_1', 'dana', 'dana@example.com', 'open')`,
		`INSERT INTO portal_thread_events (id, thread_id, event_type, author_id, author_email, body, format, deleted_at) VALUES
			('new', 'th_1', 'comment', 'dana', 'dana@example.com', '**January** works for the desk', 'markdown', NULL),
			('old', 'th_1', 'comment', 'dana', 'dana@example.com', '# Opening', NULL, NULL),
			('gone', 'th_1', 'comment', 'dana', 'dana@example.com', 'January', 'markdown', NOW())`,
		`INSERT INTO portal_thread_files (page_id, event_id, resource_id, name, position) VALUES
			('kp_1', 'new', 'r_photo', 'booking.png', 1), ('kp_1', 'new', 'r_paper', 'plan.pdf', 0), ('kp_1', 'new', 'r_hers', 'pay.xlsx', 2), ('kp_1', 'old', 'r_phone', 'desk.heic', 0)`,
	} {
		_, err := db.ExecContext(t.Context(), q)
		require.NoError(t, err)
	}
	down, stops := testdb.Stopping(t, dsn)
	r := &Reader{
		Items: library{"r_photo": {"mia@example.com", "image/png"}, "r_paper": {"mia@example.com", "application/pdf"}, "r_phone": {"mia@example.com", "image/heic"}, "r_hers": {"dana@example.com", "text/csv"}},
		Each: func(ctx context.Context, _, stmt string, values []any, one func(scan Scan) error) error {
			rows, err := down.QueryContext(ctx, stmt, values...)
			if err != nil {
				return err
			}
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				if err := one(rows.Scan); err != nil {
					return err
				}
			}
			return rows.Err()
		},
	}
	all, mia := []string{"new", "old", "gone", "none"}, project.Actor{Email: "mia@example.com"}
	texts, err := r.Texts(t.Context(), all, func(id string) bool { return id == "old" })
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"new": "January works for the desk", "old": "Opening"}, texts)
	held, err := r.Holding(t.Context(), all, []string{"january", "desk", "march"})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"new": "january desk", "old": ""}, held)
	files, err := r.Files(t.Context(), mia, all)
	require.NoError(t, err)
	assert.Equal(t, map[string][]File{
		"new": {{ResourceID: "r_paper", Name: "plan.pdf", Path: "/portal/resources/r_paper"}, {ResourceID: "r_photo", Name: "booking.png", Path: "/portal/resources/r_photo", Picture: true}},
		"old": {{ResourceID: "r_phone", Name: "desk.heic", Path: "/portal/resources/r_phone"}},
	}, files, "in the order they came, without the one she does not open")
	_, err = r.Files(t.Context(), project.Actor{}, all)
	require.ErrorContains(t, err, "the library is down")

	stops.EachRead(t, "comments", func() error {
		_, texts := r.Texts(t.Context(), all, func(string) bool { return false })
		_, held := r.Holding(t.Context(), all, []string{"desk"})
		_, files := r.Files(t.Context(), mia, all)
		return errors.Join(texts, held, files)
	})
	r.Items = nil
	files, err = r.Files(t.Context(), mia, all)
	require.NoError(t, err)
	assert.Empty(t, files)
	assert.Equal(t, strings.Repeat("a", MaxText)+"…", OneLine(strings.Repeat("a", MaxText+1)))
}
