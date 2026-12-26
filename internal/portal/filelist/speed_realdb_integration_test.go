//go:build integration

package filelist

import (
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// manyFiles are 340,000 files in 100 libraries, some with a text, and 2,000
// shares, as in the installation the list was slow in (#3613).
const manyFiles = `
INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, tags, uploader_sub, uploader_email, updated_at, content_text)
SELECT 'f' || i, CASE WHEN i % 10 < 8 THEN 'project' ELSE 'persona' END, 'lib' || i % 100, 'folder-' || i % 37 || '/part-' || i % 400,
	w[1 + i % 8] || i || '.csv', w[1 + i / 3 % 8] || ' ' || i, '', (ARRAY['image/png', 'application/pdf', 'text/csv; charset=utf-8', 'text/x-log'])[1 + i % 4], i, 'k' || i, 'mcp://resources/f' || i,
	CASE WHEN i % 4 = 0 THEN ARRAY[w[1 + i / 5 % 8]] ELSE '{}' END, 'u' || i % 60, 'u' || i % 60 || '@example.com', NOW() - i % 650 * INTERVAL '1 day',
	CASE WHEN i % 10 = 1 THEN 'the harbor ledger of ' || w[1 + i / 7 % 8] ELSE '' END
FROM generate_series(1, 340000) i, (SELECT ARRAY['sales', 'returns', 'camera', 'invoice', 'plan', 'route', 'budget', 'label'] AS w) words`

const manyShares = `
INSERT INTO portal_shares (id, token, created_by, resource_id, shared_with_email, permission)
SELECT 's' || i, 't' || i, 'bob@example.com', 'f' || i * 101, 'ann@example.com', 'viewer' FROM generate_series(1, 2000) i`

// theirFolders records the folders of the files, as every write of a file does.
const theirFolders = `
INSERT INTO resource_folders (scope, scope_id, path)
SELECT DISTINCT scope, scope_id, path FROM resources UNION SELECT DISTINCT scope, scope_id, split_part(path, '/', 1) FROM resources`

func TestTheFirstPageOfAllFilesIsFast_RealDB(t *testing.T) {
	db := testdb.New(t)
	for _, q := range []string{manyFiles, manyShares, theirFolders, "VACUUM (ANALYZE, PARALLEL 0) resources, resource_folders, portal_shares"} {
		_, err := db.ExecContext(t.Context(), q)
		require.NoError(t, err)
	}
	s := &Store{DB: db}
	admin := Caller{Claims: resource.Claims{Sub: "u-root", IsAdmin: true}, Key: "root@example.com"}
	// Seven of the 100 libraries, and what is shared with her.
	member := Caller{Claims: resource.Claims{Sub: "u-ann", Email: "ann@example.com", Personas: []string{"lib8", "lib9", "lib18", "lib19", "lib28", "lib29", "lib38"}}, Key: "ann@example.com"}
	for who, c := range map[string]Caller{"administrator": admin, "member": member} {
		for name, req := range map[string]listquery.Request{
			"all": {}, "newest": {Sort: "changed", Desc: true}, "one kind": {Filters: map[string][]string{"kind": {"pdf"}}},
			"a word in many names": {Query: "sales"}, "a word in many texts": {Query: "ledger"}, "a word in no file": {Query: "zeppelin"},
		} {
			req.Page, req.PerPage = 1, 50
			for part, limit := range map[string]time.Duration{Rows: time.Second, Numbers: 2 * time.Second} {
				testdb.Within(t, limit, who+", "+name+", "+part, func() error {
					_, err := s.List(t.Context(), c, Asked{Request: req, Only: part})
					return err
				})
			}
		}
	}

	for who, c := range map[string]Caller{"administrator": admin, "member": member} {
		for _, words := range []string{"part-39", "zeppelin"} {
			testdb.Within(t, time.Second, who+", folders with "+words, func() error {
				_, err := s.Folders(t.Context(), c, Place{}, words)
				return err
			})
		}
	}

	all, err := s.List(t.Context(), member, Asked{Request: listquery.Request{Page: 1, PerPage: 50}})
	require.NoError(t, err)
	var visible int
	require.NoError(t, count(t, db, &visible))
	assert.Equal(t, visible, all.Total, "the member's list is of the files they can open")
	byKind := 0
	for _, v := range all.Filters[filterKind] {
		byKind += v.Count
	}
	assert.Equal(t, visible, byKind)
}

func count(t *testing.T, db *sql.DB, n *int) error {
	t.Helper()
	return db.QueryRowContext(t.Context(), `SELECT count(*) FROM resources WHERE scope = 'persona' AND scope_id IN ('lib8', 'lib9', 'lib18', 'lib19', 'lib28', 'lib29', 'lib38')
		OR id IN (SELECT resource_id FROM portal_shares WHERE shared_with_email = 'ann@example.com')`).Scan(n)
}
