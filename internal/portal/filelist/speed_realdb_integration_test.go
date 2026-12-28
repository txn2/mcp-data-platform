//go:build integration

package filelist

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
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

	// An upload of 5,000 files is one row, and the others are still there.
	_, err := db.ExecContext(t.Context(), `INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email, updated_at)
		SELECT 'up' || i, 'persona', 'lib8', 'photos', i || '.jpg', 'Photo ' || i, '', 'image/jpeg', i, 'up' || i, 'mcp://resources/up' || i, 'u-ann', 'ann@example.com', NOW() + i * INTERVAL '0.5 seconds' FROM generate_series(1, 5000) i`)
	require.NoError(t, err)
	byUpload := Asked{Request: listquery.Request{Sort: "changed", Desc: true, Page: 1, PerPage: 20}, ByUpload: true}
	for who, c := range map[string]Caller{"administrator": admin, "member": member} {
		testdb.Within(t, 300*time.Millisecond, who+", by upload", func() error {
			page, err := s.List(t.Context(), c, byUpload)
			if err == nil {
				assert.Len(t, page.Items, 20)
				assert.True(t, page.Capped)
				assert.Equal(t, &Upload{Files: 5000}, page.Items[0].Upload)
			}
			return err
		})
	}
	for name, req := range map[string]listquery.Request{"largest": {Sort: "size", Desc: true}, "tables": {Sort: "changed", Desc: true, Filters: map[string][]string{"group": {"tables"}}}} {
		req.Page, req.PerPage = 1, 5
		testdb.Within(t, 300*time.Millisecond, "administrator, "+name+", on Home", func() error {
			_, err := s.List(t.Context(), admin, Asked{Request: req, Only: Rows})
			return err
		})
	}
	// A project with a library of 3,400 files, and one that only has two links.
	_, err = db.ExecContext(t.Context(), `INSERT INTO projects (id, name, created_by) VALUES ('lib1', 'Large', 'x'), ('few', 'Few', 'x')`)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), `INSERT INTO project_links (project_id, kind, item_id, linked_by) VALUES ('few', 'resource', 'f8', 'x'), ('few', 'resource', 'f18', 'x')`)
	require.NoError(t, err)
	linkfilter.InstallTrees(func(context.Context) ([][]project.Ref, error) {
		return [][]project.Ref{{{ID: "lib1", Name: "Large"}}, {{ID: "few", Name: "Few"}}}, nil
	})
	t.Cleanup(func() { linkfilter.InstallTrees(nil) })
	for id, c := range map[string]Caller{"lib1": admin, "few": member} {
		for how, in := range map[string]Asked{
			"by upload": {ByUpload: true, Request: listquery.Request{Sort: "changed", Desc: true}},
			"by name":   {Only: Rows, Request: listquery.Request{Sort: "name"}},
		} {
			in.Page, in.PerPage, in.Filters = 1, 5, map[string][]string{linkfilter.ProjectFilter: {id}}
			testdb.Within(t, 300*time.Millisecond, "the project "+id+" on Home, "+how, func() error {
				page, err := s.List(t.Context(), c, in)
				if err == nil {
					assert.NotEmpty(t, page.Items)
				}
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
