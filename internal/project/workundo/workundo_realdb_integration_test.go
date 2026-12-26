//go:build integration

package workundo

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/workarchive"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
)

var (
	priya = project.Actor{Email: "priya@example.com"}
	sam   = project.Actor{Email: "sam@example.com"}
)

type callerKey struct{}

func as(a project.Actor) context.Context {
	return context.WithValue(context.Background(), callerKey{}, a)
}

// world is a project Priya leads and Sam is a Member of, on a real database.
type world struct {
	t    *testing.T
	db   *sql.DB
	p    *project.Service
	work *workitem.Service
	undo *Service
	arch *workarchive.Service
}

func newWorld(t *testing.T) *world {
	t.Helper()
	db := testdb.New(t)
	w := &world{t: t, db: db, p: &project.Service{Repo: projectstore.New(db)}}
	w.work = &workitem.Service{DB: db, Projects: w.p}
	caller := func(ctx context.Context) (project.Actor, bool) {
		a, ok := ctx.Value(callerKey{}).(project.Actor)
		return a, ok
	}
	w.undo = &Service{DB: db, Projects: w.p, Steps: undo.New(db), Actor: caller}
	w.undo.Register()
	w.arch = &workarchive.Service{DB: db, Work: w.work, Undo: &workarchive.Undo{Steps: w.undo.Steps, Actor: caller}}
	w.arch.Undo.Register(w.arch)
	require.NoError(t, projectstore.New(db).Insert(context.Background(),
		&project.Project{ID: "prj_1", Name: "Harbor Street", Status: project.StatusActive}, project.Member{Email: priya.Email, Role: project.RoleLead, AddedBy: priya.Email}))
	_, err := w.p.SetMember(context.Background(), priya, "prj_1", project.MemberInput{Email: sam.Email, Role: project.RoleMember}, nil)
	require.NoError(t, err)
	return w
}

func (w *world) item(epic, title string) *workitem.Item {
	w.t.Helper()
	it, err := w.work.CreateItem(context.Background(), sam, workitem.ItemInput{Project: "prj_1", Epic: epic, Title: title})
	require.NoError(w.t, err)
	return it
}

func (w *world) epic(title string) *workitem.Epic {
	w.t.Helper()
	e, err := w.work.CreateEpic(context.Background(), sam, workitem.EpicInput{Project: "prj_1", Title: title, Due: "2027-01-18"})
	require.NoError(w.t, err)
	return e
}

func (w *world) count(q string, args ...any) (n int) {
	w.t.Helper()
	require.NoError(w.t, w.db.QueryRowContext(context.Background(), q, args...).Scan(&n))
	return n
}

// TestNewWorkIsTakenBackRealDB (#3318): an item and an epic made a moment ago go
// with their page, their place and their history, once, and only for the person
// who made them.
func TestNewWorkIsTakenBackRealDB(t *testing.T) {
	w := newWorld(t)
	it, e := w.item("", "Order the tills"), w.epic("Open the store")
	for _, page := range []string{it.ID, e.ID} {
		ticket := w.undo.Created(context.Background(), sam.Email, "prj_1", page)
		require.NotNil(t, ticket)
		require.ErrorIs(t, undotest.TakeOn(as(priya), w.undo.Steps, ticket.ID, priya.Email), undo.ErrNotThere)
		require.NoError(t, undotest.TakeOn(as(sam), w.undo.Steps, ticket.ID, sam.Email))
		assert.Zero(t, w.count(`SELECT COUNT(*) FROM project_work WHERE page_id = $1`, page))
		assert.Zero(t, w.count(`SELECT COUNT(*) FROM portal_knowledge_pages WHERE id = $1`, page))
		assert.Zero(t, w.count(`SELECT COUNT(*) FROM item_attribute_values WHERE item_id = $1`, page))
		assert.Zero(t, w.count(`SELECT COUNT(*) FROM project_events WHERE subject_id = $1`, page))
		require.ErrorIs(t, undotest.TakeOn(as(sam), w.undo.Steps, ticket.ID, sam.Email), undo.ErrNotThere)
	}
	again := w.item("", "Order the tills")
	assert.Greater(t, again.Number, e.Number, "a number is never used twice")
	assert.Nil(t, (*Service)(nil).Created(context.Background(), sam.Email, "prj_1", again.ID))
}

// TestWorkSomethingHappenedToStaysRealDB (#3318): a change, a comment, an item
// that waits for it, work in the epic, and a person who is no longer a Member.
func TestWorkSomethingHappenedToStaysRealDB(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	stays := func(page, why string) {
		t.Helper()
		ticket := w.undo.Created(ctx, sam.Email, "prj_1", page)
		require.ErrorIs(t, undotest.TakeOn(as(sam), w.undo.Steps, ticket.ID, sam.Email), undo.ErrChanged, why)
		assert.Equal(t, 1, w.count(`SELECT COUNT(*) FROM project_work WHERE page_id = $1`, page), why)
	}
	changed := w.item("", "Changed")
	due := "2026-12-31"
	_, err := w.work.UpdateItem(ctx, priya, changed.ID, "", workitem.ItemChange{Due: &due})
	require.NoError(t, err)
	stays(changed.ID, "someone gave it a day")

	discussed := w.item("", "Discussed")
	_, err = w.db.ExecContext(ctx, `INSERT INTO portal_threads (id, kind, target_type, knowledge_page_id, author_id, author_email) VALUES ('thr_1', 'comment', 'knowledge_page', $1, 'p', $2)`, discussed.ID, priya.Email)
	require.NoError(t, err)
	stays(discussed.ID, "someone commented on it")

	waited := w.item("", "Waited for")
	_, err = w.work.CreateItem(ctx, priya, workitem.ItemInput{Project: "prj_1", Title: "Waits", State: workitem.StateBlocked, BlockedBy: waited.ID})
	require.NoError(t, err)
	stays(waited.ID, "another item waits for it")

	epic := w.epic("Open the store")
	w.item(epic.ID, "In the epic")
	stays(epic.ID, "it holds work")

	left := w.item("", "Left behind")
	ticket := w.undo.Created(ctx, sam.Email, "prj_1", left.ID)
	require.NoError(t, w.p.RemoveMember(ctx, priya, "prj_1", sam.Email, ""))
	require.ErrorIs(t, undotest.TakeOn(as(sam), w.undo.Steps, ticket.ID, sam.Email), undo.ErrNotAllowed, "Sam is not on the project any more")
	assert.Equal(t, 1, w.count(`SELECT COUNT(*) FROM project_work WHERE page_id = $1`, left.ID))
}

// TestArchivingIsTakenBackRealDB (#3318): all of it, each item to the place it
// had, or none of it when one was changed since.
func TestArchivingIsTakenBackRealDB(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	a, b, c := w.item("", "a"), w.item("", "b"), w.item("", "c")
	_, ticket, err := w.arch.ArchiveKept(ctx, priya, []string{a.ID, b.ID}, "prj_1")
	require.NoError(t, err)
	require.NotNil(t, ticket)
	require.NoError(t, undotest.TakeOn(as(priya), w.undo.Steps, ticket.ID, priya.Email))
	list, err := w.work.List(ctx, sam, workitem.ItemFilter{})
	require.NoError(t, err)
	titles := []string{}
	for _, it := range list {
		titles = append(titles, it.Title)
	}
	assert.Equal(t, []string{"a", "b", "c"}, titles, "each is where it was")
	assert.Equal(t, 2, w.count(`SELECT COUNT(*) FROM project_events WHERE action = 'work_restored'`))

	_, ticket, err = w.arch.ArchiveKept(ctx, priya, []string{a.ID, b.ID, c.ID}, "prj_1")
	require.NoError(t, err)
	_, err = w.arch.Restore(ctx, priya, []string{b.ID}, "prj_1")
	require.NoError(t, err)
	require.ErrorIs(t, undotest.TakeOn(as(priya), w.undo.Steps, ticket.ID, priya.Email), undo.ErrChanged)
	assert.Equal(t, 2, w.count(`SELECT COUNT(*) FROM project_work WHERE archived_at IS NOT NULL`), "nothing else came back")

	cleared, err := w.arch.ArchiveClosedBefore(ctx, priya, "prj_1", "2027-01-01", 0)
	require.NoError(t, err)
	assert.Nil(t, cleared.Undo, "nothing was archived")
	_, err = w.arch.Archive(ctx, sam, []string{b.ID}, "prj_1")
	require.NoError(t, err)
	assert.Equal(t, 2, w.count(`SELECT COUNT(*) FROM project_work WHERE archived_at IS NOT NULL`), "a Member archives nothing")
}

// TestAnEpicClosesWithItsOpenWorkMovedRealDB (#3321): the open items go to the
// epic chosen, as one change, and nothing is changed when there are more than
// the person saw.
func TestAnEpicClosesWithItsOpenWorkMovedRealDB(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	from, to := w.epic("Open the store"), w.epic("First month")
	one, two := w.item(from.ID, "one"), w.item(from.ID, "two")
	state, done := workitem.StateClosed, workitem.OutcomeDone
	closed := w.item(from.ID, "closed")
	_, err := w.work.UpdateItem(ctx, sam, closed.ID, "", workitem.ItemChange{State: &state, Outcome: &done})
	require.NoError(t, err)

	status := workitem.EpicClosed
	_, err = w.work.UpdateEpic(ctx, sam, from.ID, "", workitem.EpicChange{Status: &status, MoveOpenTo: to.ID, Open: 1})
	var conflict *workitem.ConflictError
	require.ErrorAs(t, err, &conflict)
	assert.Equal(t, "Open the store holds 2 open work items now, not 1. Nothing was changed.", conflict.Msg)
	assert.Equal(t, 3, w.count(`SELECT COUNT(*) FROM project_work WHERE epic_id = $1`, from.ID))

	got, err := w.work.UpdateEpic(ctx, sam, from.ID, "", workitem.EpicChange{Status: &status, MoveOpenTo: to.Reference, Open: 2})
	require.NoError(t, err)
	assert.Equal(t, workitem.EpicClosed, got.Status)
	assert.ElementsMatch(t, []string{one.ID, two.ID}, got.Moved)
	assert.Equal(t, 1, w.count(`SELECT COUNT(*) FROM project_work WHERE epic_id = $1`, from.ID))
	assert.Equal(t, 2, w.count(`SELECT COUNT(*) FROM project_events WHERE action = $1 AND from_value = $2 AND to_value = $3`, projectevent.WorkMoved, from.ID, to.ID))
	for _, c := range []workitem.EpicChange{{MoveOpenTo: from.ID}, {MoveOpenTo: from.ID, Status: &status}} {
		_, err = w.work.UpdateEpic(ctx, sam, to.ID, "", c)
		require.ErrorAs(t, err, new(*workitem.RefusedError), "an epic that closes, and an open one to move to")
	}
}

// TestAnEpicClosesWhileOneOfItsItemsMovesRealDB (#3321): the two wait for each
// other, and the database ends neither.
func TestAnEpicClosesWhileOneOfItsItemsMovesRealDB(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	from, to := w.epic("Open the store"), w.epic("First month")
	one, two := w.item(from.ID, "one"), w.item(from.ID, "two")
	status := workitem.EpicClosed
	errs := testdb.AtOnce(t, w.db, `SELECT 1 FROM project_work WHERE page_id = '`+one.ID+`' FOR UPDATE`,
		func() error {
			_, err := w.work.UpdateItem(ctx, sam, one.ID, "", workitem.ItemChange{Epic: &to.ID})
			return err
		},
		func() error {
			_, err := w.work.UpdateEpic(ctx, sam, from.ID, "", workitem.EpicChange{Status: &status, MoveOpenTo: to.ID, Open: 2})
			return err
		})
	require.NoError(t, errs[0])
	var conflict *workitem.ConflictError
	require.ErrorAs(t, errs[1], &conflict, "the person saw two, and one is left")
	_, err := w.work.UpdateEpic(ctx, sam, from.ID, "", workitem.EpicChange{Status: &status, MoveOpenTo: to.ID, Open: 1})
	require.NoError(t, err)
	assert.Equal(t, 2, w.count(`SELECT COUNT(*) FROM project_work WHERE epic_id = $1 AND page_id IN ($2, $3)`, to.ID, one.ID, two.ID))
}

// TestAProjectIsDeletedWhileItsWorkChangesRealDB (#3316): the change is made or
// finds nothing, and the delete goes through.
func TestAProjectIsDeletedWhileItsWorkChangesRealDB(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	one := w.item("", "one")
	title := "One more"
	errs := testdb.AtOnce(t, w.db, `SELECT 1 FROM project_work WHERE page_id = '`+one.ID+`' FOR UPDATE`,
		func() error {
			_, err := w.work.UpdateItem(ctx, sam, one.ID, "", workitem.ItemChange{Title: &title})
			return err
		},
		func() error { return w.p.Delete(ctx, priya, "prj_1") })
	require.NoError(t, errs[1])
	assert.Zero(t, w.count(`SELECT COUNT(*) FROM project_work`))
}

// TestAProjectKeepsAnOngoingEpicRealDB (#3321): of two ongoing epics archived at
// once one stays, and a new one the project is left with is not taken back.
func TestAProjectKeepsAnOngoingEpicRealDB(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	more, err := w.work.CreateEpic(ctx, sam, workitem.EpicInput{Project: "prj_1", Title: "Repairs", Ongoing: true})
	require.NoError(t, err)
	ticket := w.undo.Created(ctx, sam.Email, "prj_1", more.ID)
	require.NotNil(t, ticket)
	var first string
	require.NoError(t, w.db.QueryRow(`SELECT page_id FROM project_work WHERE perpetual AND page_id <> $1`, more.ID).Scan(&first))
	status := workitem.EpicArchived
	archive := func(id string) func() error {
		return func() error {
			_, err := w.work.UpdateEpic(ctx, sam, id, "", workitem.EpicChange{Status: &status})
			return err
		}
	}
	errs := testdb.AtOnce(t, w.db, `SELECT 1 FROM projects WHERE id = 'prj_1' FOR UPDATE`, archive(first), archive(more.ID))
	require.NoError(t, errs[0])
	require.ErrorContains(t, errs[1], "a project keeps one active ongoing epic; Repairs is the last")
	require.ErrorIs(t, undotest.TakeOn(as(sam), w.undo.Steps, ticket.ID, sam.Email), undo.ErrChanged)
	assert.Equal(t, 1, w.count(`SELECT COUNT(*) FROM project_work WHERE page_id = $1`, more.ID))
}

// TestAnItemShowsWhatWaitsAndWhatWasWrittenRealDB (#3320): the items waiting for
// it, how the one it waits for stands, a reason changed while Blocked, and each
// change of its title or text by the versions of its page.
func TestAnItemShowsWhatWaitsAndWhatWasWrittenRealDB(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	tills := w.item("", "Order the tills")
	waits, err := w.work.CreateItem(ctx, sam, workitem.ItemInput{Project: "prj_1", Title: "Test the tills", State: workitem.StateBlocked, BlockedBy: tills.Reference, Assignee: sam.Email})
	require.NoError(t, err)
	_, got, err := w.work.Get(ctx, priya, tills.ID, "")
	require.NoError(t, err)
	require.Len(t, got.Waiting, 1)
	assert.Equal(t, []string{waits.Reference, "Test the tills", workitem.StateBlocked, sam.Email}, []string{got.Waiting[0].Reference, got.Waiting[0].Title, got.Waiting[0].State, got.Waiting[0].Assignee})

	reason, title, text := "The supplier says Friday", "Test all the tills", "One sale each."
	changed, err := w.work.UpdateItem(ctx, sam, waits.ID, "", workitem.ItemChange{BlockedReason: &reason, BaseVersion: waits.Version})
	require.NoError(t, err)
	assert.Equal(t, reason, changed.BlockedReason)
	assert.Equal(t, workitem.StateBacklog, changed.BlockedBy.State)
	_, err = w.work.UpdateItem(ctx, priya, waits.ID, "", workitem.ItemChange{Title: &title, BaseVersion: waits.Version})
	var conflict *workitem.ConflictError
	require.ErrorAs(t, err, &conflict)
	assert.Equal(t, sam.Email, conflict.By)
	assert.False(t, conflict.At.IsZero())
	assert.Contains(t, conflict.Msg, "changed what it waits for")

	_, err = w.work.UpdateItem(ctx, priya, waits.ID, "", workitem.ItemChange{Title: &title, Text: &text})
	require.NoError(t, err)
	_, got, err = w.work.Get(ctx, priya, waits.ID, "")
	require.NoError(t, err)
	last := got.History[len(got.History)-2:]
	assert.Equal(t, []string{projectevent.WorkRenamed, "1", "2"}, []string{last[0].Action, last[0].From, last[0].To})
	assert.Equal(t, projectevent.WorkDescribed, last[1].Action)
	assert.Equal(t, 1, w.count(`SELECT COUNT(*) FROM portal_knowledge_page_versions WHERE page_id = $1 AND version = 2 AND title = $2`, waits.ID, title))
	assert.Equal(t, 1, w.count(`SELECT COUNT(*) FROM project_work WHERE page_id = $1 AND changed_at IS NOT NULL`, waits.ID))
}
