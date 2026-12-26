//go:build integration

package timeline

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// TestWrongQuestionsRealDB (#3322): what the page cannot be asked is said in
// words, on the list, the table and the filters alike.
func TestWrongQuestionsRealDB(t *testing.T) {
	s, ctx, who := opening(t), context.Background(), project.Actor{Email: dana}
	for says, a := range map[string]Ask{
		"The end date is before the start date.": {From: at(9, 0, 0), To: at(8, 0, 0)},
		`kinds holds "secrets"`:                  {Kinds: []string{"secrets"}},
		"cursor":                                 {Cursor: "???"},
	} {
		_, err := s.Lines(ctx, who, a.of("prj_a"))
		var refused *project.RefusedError
		require.ErrorAs(t, err, &refused, says)
		assert.Contains(t, refused.Msg, says)
	}
	turned := Ask{From: at(9, 0, 0), To: at(8, 0, 0)}.of("prj_a")
	_, err := s.Table(ctx, who, turned)
	require.ErrorContains(t, err, "The end date is before the start date")
	_, err = s.Offer(ctx, who, turned)
	require.ErrorContains(t, err, "The end date is before the start date")
	_, err = s.Lines(ctx, project.Actor{Email: nobody}, Ask{}.of("prj_a"))
	require.ErrorIs(t, err, project.ErrNotFound)
}

// TestAReadThatFailsIsNoEmptyProjectRealDB: a history that cannot be read is a
// failure. It is not a time in which nothing happened, nor a project that is
// not there.
func TestAReadThatFailsIsNoEmptyProjectRealDB(t *testing.T) {
	s, ctx, who := opening(t), context.Background(), project.Actor{Email: dana}
	since := at(1, 0, 0)
	s.Names = func(context.Context, []string) (map[string]string, error) {
		return nil, errors.New("the directory is away")
	}
	_, err := s.Lines(ctx, who, Ask{Text: "dana"}.of("prj_a"))
	require.ErrorContains(t, err, "the directory is away", "a search by name would find nothing")

	_, err = s.DB.Exec(`ALTER TABLE site_deployments RENAME TO deployments_gone`)
	require.NoError(t, err)
	reads := map[string]func(Ask) error{
		"lines": func(a Ask) error { _, err := s.Lines(ctx, who, a); return err },
		"table": func(a Ask) error { _, err := s.Table(ctx, who, a); return err },
		"offer": func(a Ask) error { _, err := s.Offer(ctx, who, a); return err },
	}
	for name, read := range reads {
		for part, a := range map[string]Ask{"its start": {}, "its changes": {From: since}, "a search": {From: since, Text: "acme"}} {
			err := read(a.of("prj_a"))
			require.Error(t, err, name+" "+part)
			require.NotErrorIs(t, err, project.ErrNotFound, name+" "+part)
			var refused *project.RefusedError
			assert.False(t, errors.As(err, &refused), name+" "+part)
		}
	}
	files := asked(t, s, dana, Ask{From: since, Kinds: []string{"resource"}})
	assert.NotEmpty(t, files.Lines, "what is read elsewhere is still there")
}

// TestTableOfWhatWentWrongRealDB: with only what went wrong asked for, the
// table counts what the list does; and a column in which an automation both
// changed and ran holds both.
func TestTableOfWhatWentWrongRealDB(t *testing.T) {
	s, ctx, who := opening(t), context.Background(), project.Actor{Email: dana}
	wrong, err := s.Table(ctx, who, Ask{Wrong: true, From: at(1, 0, 0)}.of("prj_a"))
	require.NoError(t, err)
	assert.Equal(t, Sum{Changes: 2, RolledBack: 2, Runs: 3, Failed: 3}, wrong.Sum)
	assert.Equal(t, asked(t, s, dana, Ask{Wrong: true, From: at(1, 0, 0)}).Sum, wrong.Sum)
	for _, row := range wrong.Rows {
		if row.Kind == project.KindAutomation {
			assert.Equal(t, []Cell{{Column: 1, Sum: Sum{Runs: 2, Failed: 2}}, {Column: 8, Sum: Sum{Runs: 1, Failed: 1}}}, row.Cells)
		}
	}

	whole, err := s.Table(ctx, who, Ask{From: at(1, 0, 0), Kinds: []string{project.KindAutomation}, Columns: 1}.of("prj_a"))
	require.NoError(t, err)
	assert.Equal(t, []TableRow{{Kind: project.KindAutomation, Cells: []Cell{{Sum: Sum{Changes: 1, Runs: 200, Failed: 3}}}}}, whole.Rows)
}

// TestASearchOfTooMuchSaysSoRealDB: a search reads the newest changes of the
// time and says how many when there were more, since an older one that holds the
// words is not in the answer.
func TestASearchOfTooMuchSaysSoRealDB(t *testing.T) {
	s := opening(t)
	find := Ask{Text: "tills december 18", Kinds: []string{KindWork, KindProject}}
	got := asked(t, s, dana, find)
	assert.Len(t, got.Lines, 1)
	assert.Zero(t, got.Searched, "all of it was read")

	_, err := s.DB.Exec(`INSERT INTO project_events (project_id, action, actor, subject_kind, subject_id, created_at)
		SELECT 'prj_a', 'described', 'dana@example.com', 'project', '', $1::timestamptz + n * INTERVAL '1 second' FROM generate_series(1, $2::int) n`, at(12, 0, 0), maxSearched)
	require.NoError(t, err)
	got = asked(t, s, dana, find)
	assert.Equal(t, maxSearched, got.Searched)
	assert.Empty(t, got.Lines, "it is older than what was read")
	find.To = at(12, 0, 0)
	assert.Len(t, asked(t, s, dana, find).Lines, 1, "a shorter time holds it")
}
