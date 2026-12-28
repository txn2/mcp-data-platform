//go:build integration

package worklist

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
)

func named(list []Dated) []string {
	out := []string{}
	for _, d := range list {
		out = append(out, d.Day+" "+d.Title)
	}
	return out
}

// TestWhatIsDueBetweenTwoDaysRealDB (#3657): open work alone, of active projects
// the reader is on, the reader's own apart from the rest.
func TestWhatIsDueBetweenTwoDaysRealDB(t *testing.T) {
	w := newWorld(t)
	w.fill()
	ctx := context.Background()
	for _, e := range []workitem.EpicInput{
		{Project: "prj_h", Title: "Interior", Due: "2027-01-06"}, {Project: "prj_h", Title: "Lights", Due: "2027-01-07"}, {Project: "prj_p", Title: "Bonuses", Due: "2026-12-31"},
	} {
		made, err := w.work.CreateEpic(ctx, priya, e)
		require.NoError(t, err)
		if e.Title == "Lights" {
			closed := workitem.EpicClosed
			_, err = w.work.UpdateEpic(ctx, priya, made.ID, "prj_h", workitem.EpicChange{Status: &closed})
			require.NoError(t, err)
		}
	}
	due := func(actor project.Actor, in Days) *Due {
		t.Helper()
		if in.From == "" {
			in.From = "2026-12-24"
		}
		in.To = "2027-01-10"
		in.Mine, in.Team, in.Epics = true, true, true
		out, err := w.lists.DueBetween(ctx, actor, in)
		require.NoError(t, err)
		return out
	}

	mine := due(priya, Days{})
	assert.Equal(t, []string{"2026-12-24 Test the tills"}, named(mine.Mine), "both ends count, and closed work does not")
	assert.Equal(t, []string{"2027-01-10 Print the signs"}, named(mine.Team), "nobody has it, and the team sees it")
	assert.Equal(t, []string{"2026-12-31 Bonuses", "2027-01-06 Interior"}, named(mine.Epics))
	assert.Equal(t, "Harbor Street", mine.Mine[0].Project.Name)
	assert.NotEmpty(t, mine.Mine[0].Reference)
	assert.Equal(t, priya.Email, mine.Mine[0].Person)
	assert.Equal(t, []string{"2026-12-01 Pay the tills team", "2026-12-24 Test the tills"}, named(due(priya, Days{Late: true}).Mine))
	assert.Equal(t, []string{"2026-12-20 Order the tills", "2026-12-24 Test the tills", "2027-01-10 Print the signs"},
		named(append(due(sam, Days{From: "2026-12-20"}).Mine, due(sam, Days{From: "2026-12-20"}).Team...)))

	// Payroll is not Sam's, by name or by asking for it.
	assert.Equal(t, []string{"2027-01-06 Interior"}, named(due(sam, Days{Late: true}).Epics))
	_, err := w.lists.DueBetween(ctx, sam, Days{From: "2026-12-01", To: "2026-12-31", Epics: true, Project: "prj_p"})
	require.ErrorIs(t, err, project.ErrNotFound)

	// An administrator opens every project and is on none; one that is asked for
	// is read.
	admin := project.Actor{Email: "root@example.com", Admin: true}
	assert.Empty(t, due(admin, Days{}).Team)
	assert.Equal(t, []string{"2026-12-31 Bonuses"}, named(due(admin, Days{Project: "prj_p"}).Epics))

	_, err = w.db.ExecContext(ctx, `UPDATE projects SET status = 'archived' WHERE id = 'prj_h'`)
	require.NoError(t, err)
	assert.Empty(t, due(sam, Days{Late: true}).Mine, "an archived project has nothing due")
}
