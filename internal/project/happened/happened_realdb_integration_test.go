//go:build integration

package happened

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/workarchive"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// office is a deployment with one handler that runs for everything in the
// project Website and the one under it, read on a database that can stop.
type office struct {
	*logtest.World
	read *Reader
}

// shelf opens the asset a1 for Dana and nothing for anybody else.
type shelf struct{}

func (shelf) Resolve(_ context.Context, a project.Actor, kind string, ids []string) (map[string]project.Item, error) {
	if a.Email != logtest.Dana.Email || kind != "asset" || !slices.Contains(ids, "a1") {
		return nil, nil
	}
	return map[string]project.Item{"a1": {ID: "a1", Name: "Floor plan", Path: "/portal/assets/a1"}}, nil
}

func opened(t *testing.T) *office {
	t.Helper()
	w := logtest.New(t)
	sc := &script.Script{Name: "tell", Source: "def main():\n    print(1)\n", OwnerEmail: logtest.Dana.Email, Enabled: true}
	require.NoError(t, scriptstore.New(w.DB).Create(t.Context(), sc, script.Author{Email: logtest.Dana.Email}))
	_, err := w.DB.ExecContext(t.Context(), `INSERT INTO script_project_handlers (script_id, project_id, sub_projects, events) VALUES ($1, $2, TRUE, $3)`,
		sc.ID, logtest.Website, pq.Array(projectevent.On))
	require.NoError(t, err)
	return &office{World: w, read: &Reader{
		DB: w.Defs.DB, Projects: w, Items: shelf{}, Logs: w.Defs.All, Base: "https://portal.example.com/",
		Discusses: func(a project.Actor) (reads, sharedOnly bool) {
			return a.Email != logtest.Vic.Email, a.Email == logtest.Noor.Email
		},
		Names: func(context.Context, []string) (map[string]string, error) {
			return map[string]string{logtest.Dana.Email: "Dana Lee", logtest.Mia.Email: "Mia Chen"}, nil
		},
	}}
}

// taken is what waits for the handler, which waits no more.
func (o *office) taken() []Row {
	o.T.Helper()
	rows, err := o.DB.QueryContext(o.T.Context(), `SELECT id, event, action, project_id, COALESCE(change_id, 0), subject_kind, subject_id, item_id,
		from_value, to_value, value_before, value_after, actor, by_agent, run_id, changed_at FROM project_handler_events ORDER BY id`)
	require.NoError(o.T, err)
	defer func() { _ = rows.Close() }()
	var out []Row
	for rows.Next() {
		var w Row
		require.NoError(o.T, rows.Scan(&w.ID, &w.Event, &w.Action, &w.Project, &w.Change, &w.SubjectKind, &w.Subject, &w.Item,
			&w.From, &w.To, &w.Before, &w.After, &w.Actor, &w.ByAgent, &w.Run, &w.At))
		out = append(out, w)
	}
	require.NoError(o.T, rows.Err())
	_, err = o.DB.ExecContext(o.T.Context(), `DELETE FROM project_handler_events`)
	require.NoError(o.T, err)
	return out
}

func (o *office) tell(who project.Actor, rows []Row) []Happened {
	o.T.Helper()
	out, err := o.read.Tell(o.T.Context(), who, rows)
	require.NoError(o.T, err)
	return out
}

// said is changes in short: what happened, and the values before and after.
func said(list []Happened) []string {
	out := []string{}
	for i := range list {
		h := &list[i]
		line := fmt.Sprintf("%s %s", h.Event, h.Action)
		if h.Before != nil || h.After != nil {
			line += fmt.Sprintf(": %v > %v", h.Before, h.After)
		}
		if len(h.LeftOut) > 0 {
			line += " without " + strings.Join(h.LeftOut, ", ")
		}
		out = append(out, line)
	}
	return out
}

// write records changes as the services do, for the ones no service of this
// deployment makes.
func (o *office) write(events ...projectevent.Event) {
	o.T.Helper()
	o.within(func(tx *sql.Tx) error { return projectevent.Write(o.T.Context(), tx, events...) })
}

func (o *office) within(do func(tx *sql.Tx) error) {
	o.T.Helper()
	tx, err := o.DB.BeginTx(o.T.Context(), nil)
	require.NoError(o.T, err)
	require.NoError(o.T, do(tx))
	require.NoError(o.T, tx.Commit())
}

func (o *office) change(item *workitem.Item, c workitem.ItemChange) {
	o.T.Helper()
	_, err := o.Work.UpdateItem(o.T.Context(), logtest.Dana, item.ID, "", c)
	require.NoError(o.T, err)
}

func (o *office) comment(id, page, body, visibility string) {
	o.T.Helper()
	_, err := threads.NewPostgresThreadStore(o.DB).CreateThread(o.T.Context(),
		threads.Thread{ID: "th_" + id, Kind: threads.ThreadKindComment, TargetType: portaldomain.TargetTypeKnowledgePage, KnowledgePageID: page,
			AuthorID: "mia", AuthorEmail: logtest.Mia.Email, Status: threads.ThreadStatusOpen, Visibility: visibility},
		threads.ThreadEvent{ID: "tev_" + id, ThreadID: "th_" + id, EventType: threads.EventTypeComment, AuthorID: "mia", AuthorEmail: logtest.Mia.Email, Body: body})
	require.NoError(o.T, err)
}

func ref[T any](v T) *T { return &v }

// TestWorkIsToldRealDB (#3740): each change to an epic or a work item with the
// value before and after, and the item as it is when it is told.
func TestWorkIsToldRealDB(t *testing.T) {
	o := opened(t)
	launch := o.Epic(logtest.Website, "Launch")
	item := o.Item(logtest.Website, "", "Order the tills")
	assert.Equal(t, []string{"created created", "assigned changed: <nil> > " + logtest.Admin.Email, "created created"}, said(o.tell(logtest.Dana, o.taken())), "an epic is its maker's")

	o.change(item, workitem.ItemChange{State: ref("blocked"), BlockedReason: ref("Paint"), Assignee: ref(logtest.Mia.Email), Due: ref("2027-01-19")})
	told := o.tell(logtest.Dana, o.taken())
	assert.ElementsMatch(t, []string{"state changed: todo > blocked", "assigned changed: <nil> > " + logtest.Mia.Email, "due changed: <nil> > 2027-01-19"}, said(told))
	assert.Equal(t, By{Email: logtest.Dana.Email, Name: "Dana Lee"}, told[0].By)
	assert.Equal(t, project.Ref{ID: logtest.Website, Name: "Website"}, told[0].Project)
	it := *told[0].Item
	assert.NotNil(t, it.Epic, "the project's ongoing work")
	it.Epic = nil
	assert.Equal(t, Item{
		Kind: "work_item", ID: item.ID, Reference: item.Reference, Title: "Order the tills", State: "blocked", Assignee: logtest.Mia.Email, Due: "2027-01-19",
		URL: "https://portal.example.com/portal/projects/" + logtest.Website + "/work/" + item.Reference,
	}, it)
	for _, c := range []struct {
		what, is string
		want     bool
	}{{AboutState, "Blocked", true}, {AboutState, "closed", false}, {AboutAssignee, "mia chen", true}, {AboutAssignee, logtest.Dana.Email, false}, {AboutPriority, "High", false}} {
		assert.Equal(t, c.want, told[0].Meets([]Condition{{What: c.what, Is: c.is}}), "%s is %s", c.what, c.is)
	}

	o.change(item, workitem.ItemChange{Epic: &launch.ID})
	told = o.tell(logtest.Dana, o.taken())
	assert.Equal(t, []string{"moved moved: Ongoing work > Launch"}, said(told))
	assert.Equal(t, &Epic{ID: launch.ID, Reference: launch.Reference, Title: "Launch"}, told[0].Item.Epic)
	assert.True(t, told[0].Meets([]Condition{{What: AboutEpic, Is: launch.Reference}}))

	o.change(item, workitem.ItemChange{State: ref("closed"), Outcome: ref("done")})
	_, err := (&workarchive.Service{DB: o.DB, Work: o.Work}).Archive(t.Context(), logtest.Dana, []string{item.Reference}, logtest.Website)
	require.NoError(t, err)
	assert.Equal(t, []string{"state changed: blocked > closed", "archived archived"}, said(o.tell(logtest.Dana, o.taken())))

	endless, err := o.Work.CreateEpic(t.Context(), logtest.Dana, workitem.EpicInput{Project: logtest.Website, Title: "Upkeep", Ongoing: true})
	require.NoError(t, err)
	o.taken()
	for _, status := range []string{"archived", "active"} {
		_, err = o.Work.UpdateEpic(t.Context(), logtest.Dana, endless.ID, "", workitem.EpicChange{Status: &status})
		require.NoError(t, err)
	}
	assert.Equal(t, []string{"archived archived: active > archived", "archived restored: archived > active"}, said(o.tell(logtest.Dana, o.taken())), "a status of an epic, and an event of its own")

	rows := o.newWork("Paint the door")
	assert.Nil(t, o.tell(logtest.Olu, rows), "a project they do not open")
	assert.Len(t, o.tell(logtest.Vic, rows), 1)
	_, err = o.DB.ExecContext(t.Context(), `UPDATE portal_knowledge_pages SET deleted_at = NOW() WHERE id = $1`, rows[0].Item)
	require.NoError(t, err)
	assert.Empty(t, o.tell(logtest.Dana, rows), "an item that is gone")
}

func (o *office) newWork(title string) []Row {
	o.T.Helper()
	o.Item(logtest.Website, "", title)
	return o.taken()
}

// TestLateWorkIsToldOnceRealDB (#3740): once for a day that passed, whichever
// replica looks, and again after a day to come; nothing that is closed.
func TestLateWorkIsToldOnceRealDB(t *testing.T) {
	o := opened(t)
	day := time.Date(2027, time.January, 20, 9, 0, 0, 0, time.UTC)
	late := &Late{DB: o.Defs.DB, Today: func() time.Time { return day }}
	item, done := o.Item(logtest.Website, "", "Order the tills"), o.Item(logtest.Website, "", "Rent a van")
	o.change(item, workitem.ItemChange{Due: ref("2027-01-19")})
	o.change(done, workitem.ItemChange{Due: ref("2027-01-19"), State: ref("closed"), Outcome: ref("done")})
	epic := o.Epic(logtest.Shop, "Opening")
	_, err := o.Work.UpdateEpic(t.Context(), logtest.Dana, epic.ID, "", workitem.EpicChange{Due: ref("2027-01-02")})
	require.NoError(t, err)
	o.taken()

	tx, err := o.DB.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	_, err = tx.ExecContext(t.Context(), `SELECT pg_advisory_xact_lock(hashtext('project_work_late'))`)
	require.NoError(t, err)
	require.NoError(t, late.Pass(t.Context()))
	assert.Empty(t, o.taken(), "another replica is looking")
	require.NoError(t, tx.Rollback())

	o.Stops.EachStatement(t, func() string { return fmt.Sprint(o.count(`project_work_late`), o.count(`project_handler_events`)) }, func() error { return late.Pass(t.Context()) })
	require.NoError(t, late.Pass(t.Context()))
	told := o.tell(logtest.Dana, o.taken())
	assert.ElementsMatch(t, []string{"late reached: <nil> > 2027-01-19", "late reached: <nil> > 2027-01-02"}, said(told))
	assert.Equal(t, By{}, told[0].By, "nobody did it")

	o.change(item, workitem.ItemChange{Due: ref("2027-01-25")})
	require.NoError(t, late.Pass(t.Context()))
	o.taken()
	day = day.AddDate(0, 0, 6)
	require.NoError(t, late.Pass(t.Context()))
	assert.Equal(t, []string{"late reached: <nil> > 2027-01-25"}, said(o.tell(logtest.Dana, o.taken())))
}

func (o *office) count(table string) (n int) {
	o.T.Helper()
	require.NoError(o.T, o.DB.QueryRowContext(o.T.Context(), `SELECT COUNT(*) FROM `+table).Scan(&n))
	return n
}

// TestWhatIsForLeadsIsLeftOutRealDB (#3740): an attribute, a field of a logbook and
// a budget that are for Leads are told to a Lead, and to a Member as something
// that is left out, without a name.
func TestWhatIsForLeadsIsLeftOutRealDB(t *testing.T) {
	o := opened(t)
	o.Group("Planning",
		attribute.Attribute{Label: "Margin", Type: attribute.TypeText, Visibility: attribute.Managers}, attribute.Attribute{Label: "Supplier", Type: attribute.TypeText},
		attribute.Attribute{Label: "Source", Type: attribute.TypeConnection}, attribute.Attribute{Label: "Hours goal", Type: attribute.TypeDuration},
		attribute.Attribute{Label: "Ceiling", Type: attribute.TypeMoney, Visibility: attribute.Managers},
		attribute.Attribute{Label: "Priority", Type: attribute.TypeChoice, Options: []attribute.Option{{Label: "High"}, {Label: "Low"}}})
	log := o.Time()
	item := o.Item(logtest.Website, "", "Order the tills")
	o.taken()

	o.Set("work_item", item.ID, `{"planning":{"margin":"12 percent","supplier":"Till Works","priority":"High"}}`)
	var source string
	require.NoError(t, o.DB.QueryRowContext(t.Context(), `SELECT id FROM attributes WHERE key = 'source'`).Scan(&source))
	o.write(projectevent.Event{Project: logtest.Website, Action: projectevent.AttributeSet, Actor: logtest.Dana.Email,
		SubjectKind: projectevent.SubjectAttribute, SubjectID: source, From: item.ID, After: "ledger"})
	rows := o.taken()
	values := func(list []Happened) map[string]string {
		out := map[string]string{}
		for _, h := range list {
			key := "none"
			if h.Attribute != nil {
				key = h.Attribute.Key + " " + h.Attribute.Label
			}
			out[key] = fmt.Sprintf("%v %v", h.After, h.LeftOut)
		}
		return out
	}
	lead := o.tell(logtest.Dana, rows)
	assert.Equal(t, map[string]string{
		"planning.margin Margin": "12 percent []", "planning.supplier Supplier": "Till Works []", "planning.priority Priority": "High []", "planning.source Source": "<nil> [values]",
	}, values(lead))
	member := o.tell(logtest.Mia, rows)
	assert.Equal(t, map[string]string{
		"none": "<nil> [attribute]", "planning.supplier Supplier": "Till Works []", "planning.priority Priority": "High []", "planning.source Source": "<nil> [values]",
	}, values(member))
	assert.True(t, member[0].Meets([]Condition{{What: AboutPriority, Is: "high"}}))
	raw, err := json.Marshal(member)
	require.NoError(t, err)
	for _, hidden := range []string{"argin", "12 percent", "ledger"} {
		assert.NotContains(t, string(raw), hidden)
	}

	made := o.Add(logtest.Dana, worklog.NewEntry{Log: "time", ID: item.ID, Day: "2027-01-12", Note: "On site", Values: logtest.Values(`{"hours":"1h 30m","rate":"80 USD"}`)})
	_, err = o.Logs.Remove(t.Context(), logtest.Dana, made.ID)
	require.NoError(t, err)
	rows = o.taken()
	lead, member = o.tell(logtest.Dana, rows), o.tell(logtest.Mia, rows)
	require.Len(t, lead, 2)
	held := Held{Values: map[string]string{"hours": "1h 30m", "rate": "80.00 USD"}, Day: "2027-01-12", Person: logtest.Dana.Email, Note: "On site"}
	assert.Equal(t, []any{"added", nil, held, &Entry{ID: made.ID, Logbook: Named{Key: "time", Label: "Time"}}, []string{}},
		[]any{lead[0].Action, lead[0].Before, lead[0].After, lead[0].Entry, lead[0].LeftOut})
	assert.Equal(t, []any{"removed", held}, []any{lead[1].Action, lead[1].Before})
	assert.True(t, lead[0].Meets([]Condition{{What: AboutLogbook, Is: "Time"}}))
	require.Len(t, member, 2)
	held.Values = map[string]string{"hours": "1h 30m"}
	assert.Equal(t, []any{held, []string{"values"}}, []any{member[0].After, member[0].LeftOut})

	reach := func(field, of string) []Row {
		t.Helper()
		fields := make([]logdef.Field, 0, len(log.Fields))
		for _, f := range log.Fields {
			fields = append(fields, logdef.Field{Attribute: f})
		}
		_, err := o.Defs.Save(t.Context(), attribute.Who(logtest.Admin), "time", logdef.Input{
			Label: "Time", On: log.On, EveryProject: true, Others: log.Others, Fields: fields, Budget: &logdef.Budget{Field: field, Attribute: of},
		}, false)
		require.NoError(t, err)
		o.taken()
		o.within(func(tx *sql.Tx) error {
			return Reached(t.Context(), tx, BudgetAt{Log: log.ID, Kind: attribute.KindWorkItem, ID: item.ID, Project: logtest.Website, Percent: 80, Call: "b1"})
		})
		return o.taken()
	}
	rows = reach("hours", "planning.hours-goal")
	for _, who := range []project.Actor{logtest.Dana, logtest.Mia} {
		got := o.tell(who, rows)
		require.Len(t, got, 1)
		assert.Equal(t, &Budget{Logbook: Named{Key: "time", Label: "Time"}, Label: "Hours goal", Goal: true, Percent: 80}, got[0].Budget, who.Email)
	}
	rows = reach("rate", "planning.ceiling")
	assert.Equal(t, "Ceiling", o.tell(logtest.Dana, rows)[0].Budget.Label)
	assert.Equal(t, []string{"budget reached without budget"}, said(o.tell(logtest.Mia, rows)))
	o.within(func(tx *sql.Tx) error {
		return Reached(t.Context(), tx, BudgetAt{Log: "gone", Kind: attribute.KindProject, ID: logtest.Website, Project: logtest.Website, Percent: 80, Call: "b2"})
	})
	rows = o.taken()
	assert.Empty(t, rows[0].Item, "a project is no item")
	assert.Empty(t, o.tell(logtest.Dana, rows), "a logbook that is gone")
}

// TestWhoReadsItIsToldRealDB (#3740): a comment to who reads discussions, linked
// work to who opens it, and who joined to everybody.
func TestWhoReadsItIsToldRealDB(t *testing.T) {
	o := opened(t)
	item := o.Item(logtest.Website, "", "Order the tills")
	_, err := o.DB.ExecContext(t.Context(), `INSERT INTO portal_knowledge_pages (id, slug, title, body, project_id) VALUES ('kp_floor', 'floor', 'The shop floor', 'x', $1)`, logtest.Website)
	require.NoError(t, err)
	o.taken()

	o.comment("one", item.ID, "Which size?", threads.VisibilityInternal)
	o.comment("two", "kp_floor", strings.Repeat("é", maxComment+5), threads.VisibilityShared)
	rows := o.taken()
	told := o.tell(logtest.Mia, rows)
	require.Len(t, told, 2)
	assert.Equal(t, []any{"Which size?", "th_one", item.Reference, []string{}}, []any{told[0].Comment.Text, told[0].Comment.Thread, told[0].Item.Reference, told[0].LeftOut})
	assert.Equal(t, []any{maxComment, []string{"comment"}}, []any{len([]rune(told[1].Comment.Text)), told[1].LeftOut})
	assert.Equal(t, &Item{Kind: "project_page", ID: "kp_floor", Title: "The shop floor", URL: "https://portal.example.com/portal/projects/" + logtest.Website + "/pages/kp_floor"}, told[1].Item)
	assert.Empty(t, o.tell(logtest.Vic, rows), "they read no discussions")
	told = o.tell(logtest.Noor, rows)
	require.Len(t, told, 1, "shared ones alone")
	assert.Equal(t, "tev_two", told[0].Comment.ID)

	linked := projectevent.Event{Project: logtest.Website, Action: projectevent.Linked, Actor: logtest.Mia.Email, SubjectKind: "asset", SubjectID: "a1"}
	o.write(linked)
	_, err = o.Projects.SetMember(t.Context(), logtest.Dana, logtest.Website, project.MemberInput{Email: logtest.Olu.Email, Role: project.RoleViewer}, nil)
	require.NoError(t, err)
	require.NoError(t, o.Projects.RemoveMember(t.Context(), logtest.Dana, logtest.Website, logtest.Olu.Email, ""))
	links := o.taken()
	told = o.tell(logtest.Dana, links)
	assert.Equal(t, []string{"linked added", "member added", "member removed"}, said(told))
	assert.Equal(t, &Linked{Kind: "asset", ID: "a1", Name: "Floor plan", URL: "https://portal.example.com/portal/assets/a1"}, told[0].Linked)
	assert.Equal(t, &Member{Kind: "person", Name: logtest.Olu.Email, Role: project.RoleViewer}, told[1].Member)
	assert.Equal(t, []string{"member added", "member removed"}, said(o.tell(logtest.Mia, links)), "a file they do not open")

	o.Time()
	o.Add(logtest.Mia, worklog.NewEntry{Log: "time", ID: item.ID, Values: logtest.Values(`{"hours":"1h"}`)})
	o.Group("Planning", attribute.Attribute{Label: "Supplier", Type: attribute.TypeText})
	o.Set("work_item", item.ID, `{"planning":{"supplier":"Till Works"}}`)
	all := append(append(rows, links...), o.taken()...)
	o.Stops.EachRead(t, "what happened", func() error {
		_, err := o.read.Tell(t.Context(), logtest.Dana, all)
		return err
	})
	bare := &Reader{DB: o.DB, Projects: o, Logs: o.Defs.All}
	told, err = bare.Tell(t.Context(), logtest.Dana, all)
	require.NoError(t, err)
	assert.Equal(t, []string{"member added", "member removed", "entry added: <nil> > {map[hours:1h] 2027-01-20 mia@example.com }", "attribute changed: <nil> > Till Works"}, said(told), "without discussions and files")
	assert.Equal(t, logtest.Dana.Email, told[0].By.Name, "an address when nothing says what they are called")
}

// TestBothDatesAreOneDueDateChangeRealDB (#3591): an automation that runs for a
// due date is told of it once when the start changed with it, with the due date
// before and after, and not for a start alone.
func TestBothDatesAreOneDueDateChangeRealDB(t *testing.T) {
	o := opened(t)
	item := o.Item(logtest.Website, "", "Order the tills")
	o.change(item, workitem.ItemChange{Due: new("2027-01-10")})
	o.taken()
	o.change(item, workitem.ItemChange{Start: new("2027-01-04"), Due: new("2027-01-15")})
	o.change(item, workitem.ItemChange{Start: new("2027-01-05")})
	told := o.tell(logtest.Dana, o.taken())
	assert.Equal(t, []string{"due changed: 2027-01-10 > 2027-01-15"}, said(told))
	assert.Equal(t, []string{"2027-01-05", "2027-01-15"}, []string{told[0].Item.Start, told[0].Item.Due})
}
