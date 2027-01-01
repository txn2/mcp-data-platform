//go:build integration

package workitem_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// planned is an epic or a work item, from the 10th to the 20th of January.
type planned struct {
	what, page, startAttr, dueAttr string
	// change is a change of it by the Lead: of its dates, its title, whose it is
	// and whether it is closed.
	change func(c change) error
	// now is its two days and the last entry of its history.
	now func() (days [2]string, last workitem.Change)
}

type change struct {
	start, due, title, who *string
	closed                 bool
	base                   int
}

func website(t *testing.T) (*sql.DB, []planned) {
	t.Helper()
	db := testdb.New(t)
	store := projectstore.New(db)
	w := &workitem.Service{DB: db, Projects: &project.Service{Repo: store}, Now: time.Now, Team: func(context.Context, string, string) bool { return true }}
	require.NoError(t, store.Insert(ctx, &project.Project{ID: "prj_1", Name: "Website", Status: project.StatusActive}, project.Member{Email: lead.Email, Role: project.RoleLead, AddedBy: lead.Email}))
	e, err := w.CreateEpic(ctx, lead, workitem.EpicInput{Project: "prj_1", Title: "Launch", Start: "2027-01-10", Due: "2027-01-20"})
	require.NoError(t, err)
	it, err := w.CreateItem(ctx, lead, workitem.ItemInput{Project: "prj_1", Title: "Order the tills", State: "todo", Start: "2027-01-10", Due: "2027-01-20"})
	require.NoError(t, err)
	return db, []planned{
		{
			what: "an epic", page: e.ID, startAttr: "atr_epic_start", dueAttr: "atr_epic_due",
			change: func(c change) error {
				out := workitem.EpicChange{Start: c.start, Due: c.due, Title: c.title, Owner: c.who, BaseVersion: c.base}
				if c.closed {
					out.Status = new("closed")
				}
				_, err := w.UpdateEpic(ctx, lead, e.ID, "", out)
				return err
			},
			now: func() ([2]string, workitem.Change) {
				now, _, err := w.Get(ctx, lead, e.ID, "")
				require.NoError(t, err)
				return [2]string{now.Start, now.Due}, now.History[len(now.History)-1]
			},
		},
		{
			what: "a work item", page: it.ID, startAttr: "atr_work_start", dueAttr: "atr_work_due",
			change: func(c change) error {
				out := workitem.ItemChange{Start: c.start, Due: c.due, Title: c.title, Assignee: c.who, BaseVersion: c.base}
				if c.closed {
					out.State, out.Outcome = new("closed"), new("done")
				}
				_, err := w.UpdateItem(ctx, lead, it.ID, "", out)
				return err
			},
			now: func() ([2]string, workitem.Change) {
				_, now, err := w.Get(ctx, lead, it.ID, "")
				require.NoError(t, err)
				return [2]string{now.Start, now.Due}, now.History[len(now.History)-1]
			},
		},
	}
}

// moved sets the due date as a server of a release that knows no start date
// does: it raises the version under the lock of the row, and compares nothing.
func (p *planned) moved(t *testing.T, on interface {
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
}, due string,
) {
	t.Helper()
	_, err := on.ExecContext(ctx, `UPDATE project_work SET version = version + 1 WHERE page_id = $1`, p.page)
	require.NoError(t, err)
	_, err = on.ExecContext(ctx, `UPDATE item_attribute_values SET text_value = $3 WHERE item_id = $1 AND attribute_id = $2`, p.page, p.dueAttr, due)
	require.NoError(t, err)
}

// TestDatesAreHeldToEachOtherUnderTheLockRealDB (#3591): a change that waits for
// another is checked against the dates that one left, and its history has them.
func TestDatesAreHeldToEachOtherUnderTheLockRealDB(t *testing.T) {
	db, all := website(t)
	for _, p := range all {
		// during makes the change while another that moves the due date is not over.
		during := func(due string, c change) error {
			tx, err := db.BeginTx(ctx, nil)
			require.NoError(t, err)
			defer func() { _ = tx.Rollback() }() // committed below
			p.moved(t, tx, due)
			done := make(chan error, 1)
			go func() { done <- p.change(c) }()
			require.Eventually(t, func() bool {
				var waits bool
				err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waits)
				return err == nil && waits
			}, 20*time.Second, 5*time.Millisecond, "the change waits for the row")
			require.NoError(t, tx.Commit())
			return <-done
		}

		var no *workitem.RefusedError
		require.ErrorAs(t, during("2027-01-12", change{start: new("2027-01-15")}), &no, p.what)
		assert.Equal(t, "The start date, 2027-01-15, is after the due date, 2027-01-12.", no.Msg)
		days, _ := p.now()
		assert.Equal(t, [2]string{"2027-01-10", "2027-01-12"}, days, p.what)

		require.NoError(t, during("2027-01-30", change{start: new("2027-01-25")}), "%s: after the due date it had, before the one it has", p.what)
		require.NoError(t, during("2027-02-10", change{start: new("2027-01-26"), due: new("2027-01-30")}), p.what)
		days, last := p.now()
		assert.Equal(t, [2]string{"2027-01-26", "2027-01-30"}, days, "%s: the due date it was read with is written over the other", p.what)
		assert.Equal(t, []string{"2027-01-25/2027-02-10", "2027-01-26/2027-01-30"}, []string{last.From, last.To}, p.what)

		var stale *workitem.ConflictError
		require.ErrorAs(t, p.change(change{start: new("2027-03-01"), base: 1}), &stale, "%s: an older version is told first", p.what)
	}
}

// TestWorkWithItsDatesTurnedAroundIsStillChangedRealDB (#3591): it is closed,
// renamed and assigned, and refused only where one of its dates is changed into a
// wrong pair.
func TestWorkWithItsDatesTurnedAroundIsStillChangedRealDB(t *testing.T) {
	db, all := website(t)
	for _, p := range all {
		p.moved(t, db, "2027-01-05")
		turned := [2]string{"2027-01-10", "2027-01-05"}
		for name, c := range map[string]change{
			"renamed": {title: new("Another title")}, "assigned": {who: new("mia@example.com")}, "sent the dates it has": {start: new("2027-01-10"), due: new("2027-01-05"), title: new("A third title")},
		} {
			require.NoError(t, p.change(c), "%s %s", p.what, name)
		}
		for _, c := range []change{{start: new("2027-01-09")}, {due: new("2027-01-06")}, {start: new("2027-01-08"), due: new("2027-01-07")}} {
			var no *workitem.RefusedError
			require.ErrorAs(t, p.change(c), &no, p.what)
			assert.Contains(t, no.Msg, "is after the due date")
		}
		require.NoError(t, p.change(change{closed: true}), p.what)
		days, last := p.now()
		assert.Equal(t, turned, days, p.what)
		assert.Equal(t, "closed", last.To, p.what)
		require.NoError(t, p.change(change{due: new("2027-01-10")}), "%s is put right", p.what)
	}
}
