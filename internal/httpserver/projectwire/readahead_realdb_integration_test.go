//go:build integration

package projectwire

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptflow/graphcache"
)

// TestReadAheadRealDB (#3633): the automations linked to a project, and the
// scripts of the applications linked to one, are read; one linked to none is
// not.
func TestReadAheadRealDB(t *testing.T) {
	m := mount(t)
	source := func(conn string) string {
		return "def main():\n    platform.call(\"trino_query\", {\"connection\": \"" + conn + "\", \"sql\": \"SELECT 1\"})\n"
	}
	for i, conn := range []string{"ahead-linked", "ahead-part", "ahead-alone"} {
		id := "00000000-0000-0000-0000-00000000000" + string(rune('1'+i))
		_, err := m.p.DB().ExecContext(t.Context(), `INSERT INTO scripts (id, name, owner_email, source_code) VALUES ($1, $2, $3, $4)`, id, conn, priya, source(conn))
		require.NoError(t, err)
	}
	for _, stmt := range []string{
		`INSERT INTO applications (id, name, owner_email, created_by) VALUES ('app1', 'shop', 'priya@example.com', 'priya@example.com')`,
		`INSERT INTO application_parts (application_id, kind, part_id, added_by) VALUES ('app1', 'script', '00000000-0000-0000-0000-000000000002', '')`,
		`INSERT INTO projects (id, name, created_by) VALUES ('p1', 'Launch', 'priya@example.com')`,
		`INSERT INTO project_links (project_id, kind, item_id, linked_by) VALUES
			('p1', 'automation', '00000000-0000-0000-0000-000000000001', ''), ('p1', 'application', 'shop', ''), ('p1', 'automation', 'gone', '')`,
	} {
		_, err := m.p.DB().ExecContext(t.Context(), stmt)
		require.NoError(t, err, stmt)
	}
	kept := func(conn string) bool {
		_, ok := inSources.Get(graphcache.KeyOf(source(conn), nil))
		return ok
	}
	require.False(t, kept("ahead-linked"))
	stopping, stop := context.WithCancel(t.Context())
	stop()
	require.Error(t, ReadAhead(stopping, m.p))
	require.NoError(t, ReadAhead(t.Context(), m.p))
	assert.True(t, kept("ahead-linked"))
	assert.True(t, kept("ahead-part"))
	assert.False(t, kept("ahead-alone"))
}
