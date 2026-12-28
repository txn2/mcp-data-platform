//go:build integration

package filelist

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// put is a file with who changed it, where, and how many minutes ago.
const put = `INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email, updated_at)
	SELECT $1::text || i, $2, NULLIF($3, ''), $4, $1::text || i || '.jpg', $1::text || i, '', 'image/jpeg', 1, $1::text || i, 'mcp://resources/' || $1::text || i, $5, $5, NOW() - ($6 * INTERVAL '1 minute') - i * INTERVAL '1 second'
	FROM generate_series(1, $7::int) i`

func TestAnUploadOfManyFilesIsOneRow_RealDB(t *testing.T) {
	db := testdb.New(t)
	for _, f := range []struct {
		name, scope, library, path, by string
		ago, files                     int
	}{
		{"photo", "persona", "lib8", "photos", "bob@example.com", 0, 300},
		{"early", "persona", "lib8", "photos", "bob@example.com", 90, 2},    // the same folder, more than an hour before
		{"other", "persona", "lib8", "photos", "ann@example.com", 10, 1},    // somebody else, in the same folder and hour
		{"plan", "persona", "lib8", "plans", "bob@example.com", 20, 1},      // another folder
		{"hidden", "persona", "secret", "photos", "bob@example.com", 0, 40}, // a library the reader cannot open
		{"given", "persona", "secret", "given", "bob@example.com", 30, 3},   // of which two files are shared with them
	} {
		_, err := db.ExecContext(t.Context(), put, f.name, f.scope, f.library, f.path, f.by, f.ago, f.files)
		require.NoError(t, err)
	}
	_, err := db.ExecContext(t.Context(), `INSERT INTO portal_shares (id, token, created_by, resource_id, shared_with_email, permission) VALUES
		('s1', 't1', 'bob@example.com', 'given1', 'ann@example.com', 'viewer'), ('s2', 't2', 'bob@example.com', 'given2', 'ann@example.com', 'viewer')`)
	require.NoError(t, err)
	s := &Store{DB: db}
	c := Caller{Claims: resource.Claims{Sub: "u-ann", Email: "ann@example.com", Personas: []string{"lib8"}}, Key: "ann@example.com"}
	rows := func(most int, filters map[string][]string) ([]string, *Page) {
		page, err := s.List(t.Context(), c, Asked{Request: listquery.Request{Sort: "changed", Desc: true, Page: 1, PerPage: most, Filters: filters}, ByUpload: true})
		require.NoError(t, err)
		out := []string{}
		for _, r := range page.Items {
			out = append(out, r.ID)
		}
		return out, page
	}

	ids, page := rows(20, nil)
	assert.Equal(t, []string{"photo1", "other1", "plan1", "given1", "given2", "early1"}, ids)
	assert.Equal(t, 300, page.Items[0].Upload.Files, "the hidden library is not counted")
	assert.Equal(t, "photos", page.Items[0].Path)
	assert.Nil(t, page.Items[1].Upload)
	assert.Nil(t, page.Items[3].Upload, "files that are only shared are listed one by one: their folder is not told")
	assert.Empty(t, page.Items[3].Path)
	assert.Equal(t, 2, page.Items[5].Upload.Files)
	assert.False(t, page.Capped)

	ids, page = rows(2, nil)
	assert.Equal(t, []string{"photo1", "other1"}, ids)
	assert.True(t, page.Capped)

	ids, _ = rows(5, map[string][]string{"group": {"tables"}})
	assert.Empty(t, ids)
}

// The files of a project are those of its own library, without a link, and
// those of other libraries that are linked to it.
func TestTheFilesOfAProject_RealDB(t *testing.T) {
	db := testdb.New(t)
	for _, f := range []struct{ name, scope, library string }{
		{"own", "project", "p1"}, {"linked", "global", ""}, {"loose", "global", ""}, {"next", "project", "p2"},
	} {
		_, err := db.ExecContext(t.Context(), put, f.name, f.scope, f.library, "plans", "bob@example.com", 0, 1)
		require.NoError(t, err)
	}
	for _, q := range []string{
		`INSERT INTO projects (id, name, created_by) VALUES ('p1', 'Harbor', 'x'), ('p2', 'Pier', 'x')`,
		`INSERT INTO project_links (project_id, kind, item_id, linked_by) VALUES ('p1', 'resource', 'linked1', 'x')`,
	} {
		_, err := db.ExecContext(t.Context(), q)
		require.NoError(t, err)
	}
	linkfilter.InstallTrees(func(context.Context) ([][]project.Ref, error) {
		return [][]project.Ref{{{ID: "p1", Name: "Harbor"}}, {{ID: "p2", Name: "Pier"}}}, nil
	})
	t.Cleanup(func() { linkfilter.InstallTrees(nil) })
	c := Caller{Claims: resource.Claims{Sub: "u-boss", Email: "boss@example.com", IsAdmin: true}, Key: "boss@example.com"}
	page, err := (&Store{DB: db}).List(t.Context(), c, Asked{Request: listquery.Request{Sort: "name", Page: 1, PerPage: 20, Filters: map[string][]string{linkfilter.ProjectFilter: {"p1"}}}})
	require.NoError(t, err)
	ids := []string{}
	for _, r := range page.Items {
		ids = append(ids, r.ID)
	}
	assert.Equal(t, []string{"linked1", "own1"}, ids)
	assert.Equal(t, 2, page.Total)
}
