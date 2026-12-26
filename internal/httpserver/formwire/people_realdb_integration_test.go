//go:build integration

package formwire

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// A sender is found by a part of the name, and a file in the trash is not
// there any more.
func TestPeople_RealDB(t *testing.T) {
	db := testdb.New(t)
	exec := func(stmt string) {
		_, err := db.ExecContext(t.Context(), stmt)
		require.NoError(t, err, stmt)
	}
	exec(`INSERT INTO users (email, first_name, last_name) VALUES ('sam@example.com', 'Sam', 'Ortiz'), ('dana@example.com', 'Dana', 'Reed')`)
	exec(`INSERT INTO resources (id, path, scope, scope_id, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email, deleted_at) VALUES
		('r1', 'a.pdf', 'user', 'u1', 'a.pdf', 'A', '', 'application/pdf', 1, 'k1', 'mcp://user/u1/a.pdf', 'u1', 'sam@example.com', NULL),
		('r2', 'b.pdf', 'user', 'u1', 'b.pdf', 'B', '', 'application/pdf', 1, 'k2', 'mcp://user/u1/b.pdf', 'u1', 'sam@example.com', NOW())`)
	d := people{db}
	for word, want := range map[string][]string{"ORT": {"sam@example.com"}, "sam ortiz": {"sam@example.com"}, "%": {}} {
		got, err := d.named(t.Context(), word)
		require.NoError(t, err)
		assert.Equal(t, want, got, word)
	}
	got, err := d.files(t.Context(), []string{"r1", "r2", "r3"})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"r1": true}, got)
	_ = db.Close()
	_, err = d.named(t.Context(), "sam")
	require.Error(t, err)
}
