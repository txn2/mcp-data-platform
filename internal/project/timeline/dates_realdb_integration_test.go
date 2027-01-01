//go:build integration

package timeline

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// TestDatesOfTheProjectAreItsHistoryRealDB (#3592): what became of a date is a
// line of the project, with its name and its days, also once it is deleted.
func TestDatesOfTheProjectAreItsHistoryRealDB(t *testing.T) {
	s := opening(t)
	for _, q := range []string{
		`INSERT INTO project_dates (id, project_id, name, first_day, last_day, deleted_at) VALUES ('d1', 'prj_a', 'Opening day', '2027-01-04', NULL, NOW()), ('d2', 'prj_a', 'Supplier closed', '2027-01-04', '2027-01-09', NULL)`,
		`INSERT INTO project_events (project_id, action, actor, subject_kind, subject_id, from_value, to_value, created_at) VALUES
			('prj_a', 'date_added', 'dana@example.com', 'date', 'd2', '', '2027-01-04/2027-01-09', '2026-12-12T09:00:00Z'),
			('prj_a', 'date_changed', 'dana@example.com', 'date', 'd2', '2027-01-04/2027-01-09', '2027-01-04/2027-01-09', '2026-12-12T09:01:00Z'),
			('prj_a', 'date_changed', 'dana@example.com', 'date', 'd1', '2027-01-03', '2027-01-04', '2026-12-12T09:02:00Z'),
			('prj_a', 'date_removed', 'dana@example.com', 'date', 'd1', '2027-01-04', '2027-01-04', '2026-12-12T09:03:00Z'),
			('prj_a', 'date_restored', 'dana@example.com', 'date', 'never', '2027-01-04', '2027-01-04', '2026-12-12T09:04:00Z')`,
	} {
		_, err := s.DB.Exec(q)
		require.NoError(t, err, q)
	}
	got := asked(t, s, dana, Ask{What: []string{"project:date"}})
	assert.Equal(t, []string{
		"restored the date a date that no longer exists, January 4 2027-01-04",
		"deleted the date Opening day, January 4 2027-01-04",
		"moved the date Opening day from January 3 2027-01-03 to January 4 2027-01-04",
		"edited the date Supplier closed",
		"added the date Supplier closed, January 4 2027-01-04–January 9 2027-01-09",
	}, sentences(got))
	page, err := s.List(t.Context(), project.Actor{Email: dana}, Query{Project: "prj_a", Actions: []string{"date_removed"}})
	require.NoError(t, err)
	require.Len(t, page.Entries, 1)
	assert.Equal(t, []string{"Deleted the date Opening day, 2027-01-04", "Opening day", "/portal/projects/prj_a/details"},
		[]string{page.Entries[0].Summary, page.Entries[0].Name, page.Entries[0].Path})
}
