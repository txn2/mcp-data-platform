//go:build integration

package itemlist

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// manyFiles are 340,000 files, half of them in the global library, in 310
// folders of each of 51 libraries, as many as a large installation has (#3628).
const manyFiles = `
	INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, updated_at)
	SELECT 'f' || i, CASE WHEN i % 2 = 0 THEN 'global' ELSE 'persona' END, CASE WHEN i % 2 = 1 THEN 'lib' || i % 100 END,
	       'folder-' || i / 100 % 10 || '/part-' || i / 100 % 300, i || '.csv', 'File ' || i, '', 'text/csv', i, 'k' || i, 'mcp://resources/f' || i, 's', NOW() - i * INTERVAL '1 minute'
	  FROM generate_series(1, 340000) i`

// theirFolders records the folders of the files, as every write of a file does.
const theirFolders = `
	INSERT INTO resource_folders (scope, scope_id, path)
	SELECT DISTINCT scope, scope_id, path FROM resources UNION SELECT DISTINCT scope, scope_id, split_part(path, '/', 1) FROM resources`

func TestTheFoldersToAddAreFoundFast_RealDB(t *testing.T) {
	w := newWorld(t)
	w.exec(manyFiles)
	w.exec(theirFolders)
	w.exec("VACUUM (ANALYZE, PARALLEL 0) resources, resource_folders")
	var folders int
	require.NoError(t, w.db.QueryRow("SELECT COUNT(*) FROM resource_folders").Scan(&folders))
	require.Equal(t, 51*310, folders)
	for who, actor := range map[string]project.Actor{
		"administrator": {Email: "alex@example.com", Subject: "sub-alex", Admin: true},
		"member":        {Email: "ann@example.com", Subject: "sub-ann", Personas: []string{"lib1", "lib3"}},
	} {
		for query, total := range map[string]map[string]int{
			"":           {"administrator": folders, "member": 3 * 310},
			"part-29":    {"administrator": 51 * 11, "member": 3 * 11},
			"folder-1 3": {"administrator": 51 * 3, "member": 3 * 3},
			"sales":      {},
		} {
			testdb.Within(t, time.Second, who+", folders with "+query, func() error {
				got, err := w.list.Folders(t.Context(), actor, query)
				if err == nil && (got.Total != total[who] || len(got.Items) != min(total[who], foldersShown)) {
					t.Errorf("%s, %q: %d folders, %d shown, not %d", who, query, got.Total, len(got.Items), total[who])
				}
				if err == nil && len(got.Items) > 0 && got.Items[0].Facts["files"] == nil {
					err = errors.New("the first folder does not say what it holds")
				}
				return err
			})
		}
	}
}
