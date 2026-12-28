//go:build integration

package promptlist

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// aYearOfUse is 400 prompts and a year of audit log: 1,600 tool calls a day and
// 600 runs of prompts a day.
var aYearOfUse = []string{
	`INSERT INTO prompts (name, display_name, description, content, scope, personas, owner_email, source, status)
	 SELECT 'p' || i, 'Prompt ' || i, 'What it does', 'text', CASE WHEN i % 4 = 0 THEN 'personal' ELSE 'global' END, '{}',
	        'u' || i % 20 || '@example.com', 'operator', CASE WHEN i % 4 = 0 THEN 'draft' ELSE 'approved' END FROM generate_series(1, 400) i`,
	`INSERT INTO audit_logs (id, timestamp, tool_name, success, event_kind, parameters)
	 SELECT 'c' || i, NOW() - i * INTERVAL '52 seconds', 'trino_query', TRUE, 'mcp_tool_call', '{"sql":"SELECT 1"}' FROM generate_series(1, 600000) i`,
	`INSERT INTO audit_logs (id, timestamp, tool_name, success, event_kind, parameters)
	 SELECT 'r' || i, NOW() - i * INTERVAL '144 seconds', 'prompt', TRUE, 'prompt_serve', jsonb_build_object('prompt_id', p.id::text, 'version', 3)
	   FROM generate_series(1, 219000) i JOIN (SELECT id, row_number() OVER (ORDER BY name) AS n FROM prompts) p ON p.n = 1 + i::bigint * i % 397`,
	"VACUUM (ANALYZE, PARALLEL 0) audit_logs, prompts",
}

func TestTheMostUsedPromptsAreFastWithAYearOfLog_RealDB(t *testing.T) {
	db := testdb.New(t)
	for _, q := range aYearOfUse {
		_, err := db.ExecContext(t.Context(), q)
		require.NoError(t, err, q)
	}
	s := &Store{DB: db, Runs: true}
	in, err := ReadAsked(httptest.NewRequest("GET", "/x?sort=-runs&per_page=5", nil), false, true)
	require.NoError(t, err)
	v := Viewer{Email: "u4@example.com", Persona: "analyst"}
	testdb.Within(t, 300*time.Millisecond, "the most used prompts", func() error {
		_, err := s.List(t.Context(), v, false, in)
		return err
	})
	page, err := s.List(t.Context(), v, false, in)
	require.NoError(t, err)
	require.Len(t, page.Items, 5)
	assert.GreaterOrEqual(t, *page.Items[0].Runs, *page.Items[4].Runs)
}
