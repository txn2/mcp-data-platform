//go:build integration

package logreport_test

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/csvcell"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worklist"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logreport"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// planned is work on three projects: the group Planning is for work items and on
// in Website alone, with Shop under it by its own choice without, and Account is
// for projects.
func planned(t *testing.T) (*logtest.World, *logreport.Service) {
	t.Helper()
	w := logtest.New(t)
	admin := attribute.Who(logtest.Admin)
	group := func(g attribute.Group, fields ...attribute.Attribute) string {
		made, err := w.Attributes.SaveGroup(ctx, admin, g, true)
		require.NoError(t, err)
		for _, a := range fields {
			_, err := w.Attributes.SaveConfirmed(ctx, admin, made.Key, a, nil)
			require.NoError(t, err)
		}
		return made.ID
	}
	planning := group(attribute.Group{Label: "Planning", Kinds: []string{attribute.KindWorkItem}},
		attribute.Attribute{Label: "Department", Type: attribute.TypeChoice, Options: []attribute.Option{{Label: "Web"}, {Label: "Stores"}}},
		attribute.Attribute{Label: "Urgent", Type: attribute.TypeYesNo},
		attribute.Attribute{Label: "Estimate", Type: attribute.TypeDuration},
		attribute.Attribute{Label: "Price", Type: attribute.TypeMoney},
		attribute.Attribute{Label: "Agreed", Type: attribute.TypeMoney, Visibility: attribute.Managers},
		attribute.Attribute{Label: "Tags", Type: attribute.TypeText, Multiple: true})
	group(attribute.Group{Label: "Account", Kinds: []string{attribute.KindProject}, EveryProject: true},
		attribute.Attribute{Label: "Region", Type: attribute.TypeChoice, Options: []attribute.Option{{Label: "North"}, {Label: "South"}}})
	turn := func(in string, on bool) {
		require.NoError(t, w.Attributes.Turn(ctx, admin, attribute.Switch{Project: in, GroupID: planning, Kind: attribute.KindWorkItem, On: on}))
	}
	turn(logtest.Website, true)
	w.Set("project", logtest.Website, `{"account":{"region":"north"}}`)

	epic := w.Epic(logtest.Website, "Launch")
	add := func(in workitem.ItemInput, values string) *workitem.Item {
		it, err := w.Work.CreateItem(ctx, logtest.Admin, in)
		require.NoError(t, err)
		if values != "" {
			w.Set("work_item", it.ID, values)
		}
		return it
	}
	add(workitem.ItemInput{Project: logtest.Website, Epic: epic.Reference, Title: "Build the page", State: "todo", Assignee: logtest.Mia.Email},
		`{"planning":{"department":"web","urgent":true,"estimate":"1h 30m","price":"100 USD","agreed":"90 USD","tags":["one","two"]}}`)
	add(workitem.ItemInput{Project: logtest.Website, Epic: epic.Reference, Title: "Draw the page", State: "backlog", Assignee: logtest.Mia.Email}, `{"planning":{"department":"web","estimate":"45m","price":"20.50 EUR"}}`)
	add(workitem.ItemInput{Project: logtest.Website, Title: "=Write the text", State: "todo"}, `{"planning":{"department":"stores","urgent":false,"price":"9 USD"}}`)
	add(workitem.ItemInput{Project: logtest.Website, Title: "Sign the contract", State: "closed", Outcome: "done", Assignee: logtest.Noor.Email}, `{"planning":{"department":"stores"}}`)
	add(workitem.ItemInput{Project: logtest.Website, Title: "Nobody planned it", State: "backlog", Assignee: logtest.Dana.Email}, "")
	add(workitem.ItemInput{Project: logtest.Shop, Title: "Stock the shop", State: "todo", Assignee: logtest.Dana.Email}, `{"planning":{"department":"stores","estimate":"4h"}}`)
	gone := add(workitem.ItemInput{Project: logtest.Website, Title: "Archived", State: "closed", Outcome: "done"}, `{"planning":{"department":"web"}}`)
	add(workitem.ItemInput{Project: logtest.Harbor, Title: "Elsewhere", State: "todo", Assignee: logtest.Olu.Email}, "")
	_, err := w.DB.ExecContext(ctx, `UPDATE project_work SET archived_at = NOW() WHERE page_id = $1`, gone.ID)
	require.NoError(t, err)
	// What an item was given while the group was on says nothing once it is off.
	turn(logtest.Shop, false)
	return w, &logreport.Service{Entries: w.Logs, Items: &worklist.Service{DB: w.DB, Work: w.Work}}
}

func items(t *testing.T, s *logreport.Service, who project.Actor, a logreport.Asked) *logreport.Report {
	t.Helper()
	a.Log = logreport.WorkItems
	out, err := s.Read(ctx, who, a)
	require.NoError(t, err)
	return out
}

// listed is the ids the Work list has for the words of its address, less the ones
// it has with the test of "without" too. The list's own not_set leaves out the
// items of a project that has not turned the group on; a report counts them with
// the others that have no value, so that its rows add up to all of them.
func listed(t *testing.T, s *logreport.Service, who project.Actor, q url.Values) []string {
	t.Helper()
	if without := q["without"]; len(without) > 0 {
		all, held := maps.Clone(q), maps.Clone(q)
		delete(all, "without")
		delete(held, "without")
		held["attr"] = append(slices.Clone(q["attr"]), without...)
		has := listed(t, s, who, held)
		return slices.DeleteFunc(listed(t, s, who, all), func(id string) bool { return slices.Contains(has, id) })
	}
	q.Set("per_page", "100")
	page, err := s.Items.List(ctx, who, worklist.Scope{}, q)
	require.NoError(t, err, q)
	require.Equal(t, page.Total, len(page.Items))
	return idsOf(page.Items)
}

func idsOf(list []workitem.Item) []string {
	out := []string{}
	for _, it := range list {
		out = append(out, it.ID)
	}
	return out
}

func figure(t *testing.T, s *logreport.Service, who project.Actor, a logreport.Asked, b logreport.Behind) []string {
	t.Helper()
	a.Log = logreport.WorkItems
	page, err := s.Behind(ctx, who, a, b, worklog.Part{Limit: 100})
	require.NoError(t, err)
	assert.Nil(t, page.Entries)
	assert.Len(t, page.Items, page.Total)
	return idsOf(page.Items)
}

// filters is the filters of the Work list for a report and one of its figures:
// what its rows and its columns are by, with their keys.
func filters(a logreport.Asked, figure ...string) url.Values {
	q := url.Values{"f.state": {"backlog", "todo", "blocked"}}
	switch a.States {
	case "closed":
		q["f.state"] = []string{"closed"}
	case "any":
		delete(q, "f.state")
	}
	if a.Project != "" {
		q["f.project"], q["sub_projects"] = []string{a.Project}, []string{"true"}
	}
	for i := 0; i < len(figure); i += 2 {
		switch by, key := figure[i], figure[i+1]; {
		case by != "attribute:planning.department":
			q["f."+by] = []string{key}
		case key == "":
			q["without"] = []string{"planning.department:set:"}
		default:
			q["attr"] = []string{"planning.department:is:" + key}
		}
	}
	return q
}

// TestAReportOverWorkItemsEqualsTheWorkListRealDB (#3739): each figure of each
// report is the number of items, and the items, that the Work list has with the
// same filters.
func TestAReportOverWorkItemsEqualsTheWorkListRealDB(t *testing.T) {
	_, s := planned(t)
	for _, c := range []struct {
		who     project.Actor
		states  string
		project string
	}{
		{logtest.Mia, "", ""},
		{logtest.Mia, "open", logtest.Website},
		{logtest.Mia, "closed", ""},
		{logtest.Mia, "any", ""},
		{logtest.Dana, "any", logtest.Website},
		{logtest.Olu, "open", ""},
		{logtest.Admin, "any", ""},
	} {
		for _, by := range [][2]string{{"person", "state"}, {"project", "person"}, {"epic", ""}, {"state", "attribute:planning.department"}, {"attribute:planning.department", "state"}} {
			a := logreport.Asked{States: c.states, Project: c.project, Rows: by[0], Columns: by[1]}
			name := fmt.Sprintf("%s, %q in %q by %v", c.who.Email, c.states, c.project, by)
			got := items(t, s, c.who, a)
			all := listed(t, s, c.who, filters(a))
			assert.Equal(t, all, figure(t, s, c.who, a, logreport.Behind{}), name)
			assert.NotEmpty(t, all, name)
			total := 0
			for _, l := range got.Lines {
				// A project of a report has the ones below it, and a row is one alone.
				of := logreport.Asked{States: c.states, Project: a.Project}
				if by[0] == "project" {
					of.Project = ""
				}
				want := listed(t, s, c.who, filters(of, by[0], l.Key))
				assert.Len(t, want, l.Total.Count, name)
				assert.ElementsMatch(t, want, figure(t, s, c.who, a, logreport.Behind{Row: &l.Key}), name)
				total += l.Total.Count
				for key, cell := range l.Cells.Cells {
					want := listed(t, s, c.who, filters(of, by[0], l.Key, by[1], key))
					assert.Len(t, want, cell.Count, name)
					assert.ElementsMatch(t, want, figure(t, s, c.who, a, logreport.Behind{Row: &l.Key, Column: &key}), name)
				}
			}
			assert.Equal(t, []int{len(all), len(all)}, []int{got.Entries, total}, name)
		}
	}
}

// TestTheWordsOfAReportOverWorkItemsRealDB (#3739): what it can be asked, what
// each row is called and the order the rows are in.
func TestTheWordsOfAReportOverWorkItemsRealDB(t *testing.T) {
	w, s := planned(t)
	first := items(t, s, logtest.Mia, logreport.Asked{})
	assert.Equal(t, []string{"work_items", "count", "person", "Assignee", "5"}, []string{first.Log, first.Show, first.Rows.Key, first.Rows.Label, first.All.Total.Text})
	assert.Equal(t, []string{"Number of items"}, labelsOf(first.Choices.Shows)[2:])
	assert.Equal(t, []string{"Total estimate", "Total price"}, labelsOf(first.Choices.Shows)[:2])
	dims := labelsOf(first.Choices.Dimensions)
	assert.Equal(t, []string{"Assignee", "Project", "Epic", "State", "Week created", "Month created", "Week closed", "Month closed", "Department", "Urgent", "Region of the project"}, dims)
	assert.Equal(t, map[string]string{"Mia Chen": "2", "dana@example.com": "2", "Unassigned": "1"}, drawn(first))

	_, err := w.DB.ExecContext(ctx, `UPDATE portal_knowledge_pages SET created_at = '2026-12-31T23:30:00Z' WHERE title = 'Build the page'`)
	require.NoError(t, err)
	_, err = w.DB.ExecContext(ctx, `UPDATE portal_knowledge_pages SET created_at = '2027-01-13T12:00:00Z' WHERE title <> 'Build the page'`)
	require.NoError(t, err)
	_, err = w.DB.ExecContext(ctx, `UPDATE item_attribute_values v SET set_at = '2027-01-31T23:30:00Z' FROM portal_knowledge_pages p WHERE p.id = v.item_id AND p.title = 'Sign the contract'`)
	require.NoError(t, err)
	for name, c := range map[string]struct {
		asked  logreport.Asked
		order  []string
		totals map[string]string
	}{
		"state, in the order of the board": {logreport.Asked{Rows: "state", States: "any"}, []string{"Backlog", "To Do", "Closed"}, map[string]string{"Backlog": "2", "To Do": "3", "Closed": "1"}},
		"week created":                     {logreport.Asked{Rows: "created_week"}, []string{"Week of December 28, 2026", "Week of January 11, 2027"}, map[string]string{"Week of December 28, 2026": "1", "Week of January 11, 2027": "4"}},
		"month created":                    {logreport.Asked{Rows: "created_month"}, []string{"December 2026", "January 2027"}, map[string]string{"December 2026": "1", "January 2027": "4"}},
		"month created, further east":      {logreport.Asked{Rows: "created_month", Zone: "Europe/Berlin"}, []string{"January 2027"}, map[string]string{"January 2027": "5"}},
		"month closed":                     {logreport.Asked{Rows: "closed_month", States: "any"}, []string{"January 2027", "Not closed"}, map[string]string{"January 2027": "1", "Not closed": "5"}},
		"week closed, further east":        {logreport.Asked{Rows: "closed_week", States: "closed", Zone: "Europe/Berlin"}, []string{"Week of February 1, 2027"}, map[string]string{"Week of February 1, 2027": "1"}},
		"epic":                             {logreport.Asked{Rows: "epic"}, nil, map[string]string{"Launch, Website": "2", "Ongoing work, Website": "2", "Ongoing work, Shop": "1"}},
		"region of the project":            {logreport.Asked{Rows: "project:account.region"}, []string{"North", "None"}, map[string]string{"North": "4", "None": "1"}},
		"urgent":                           {logreport.Asked{Rows: "attribute:planning.urgent"}, nil, map[string]string{"Yes": "1", "No": "1", "None": "3"}},
		"estimate by department":           {logreport.Asked{Show: "planning.estimate", Rows: "attribute:planning.department"}, nil, map[string]string{"Web": "2h 15m", "Stores": "0m", "None": "0m"}},
		"created on a day":                 {logreport.Asked{From: "2026-12-31", To: "2026-12-31"}, nil, map[string]string{"Mia Chen": "1"}},
		"created from a day":               {logreport.Asked{From: "2027-01-01"}, nil, map[string]string{"Mia Chen": "1", "dana@example.com": "2", "Unassigned": "1"}},
		"closed on a day":                  {logreport.Asked{From: "2027-01-31", To: "2027-01-31", States: "closed"}, nil, map[string]string{"noor@example.com": "1"}},
		"closed on another day":            {logreport.Asked{From: "2027-01-31", To: "2027-01-31", States: "closed", Zone: "Europe/Berlin"}, nil, map[string]string{}},
	} {
		got := items(t, s, logtest.Mia, c.asked)
		assert.Equal(t, c.totals, drawn(got), name)
		if c.order != nil {
			order := []string{}
			for _, l := range got.Lines {
				order = append(order, l.Label)
				assert.Len(t, figure(t, s, logtest.Mia, c.asked, logreport.Behind{Row: &l.Key}), l.Total.Count, name)
			}
			assert.Equal(t, c.order, order, name)
		}
	}
	// A message names the currencies, and one is counted alone.
	price := logreport.Asked{Log: logreport.WorkItems, Show: "planning.price"}
	_, err = s.Read(ctx, logtest.Mia, price)
	var no *logreport.RefusedError
	require.ErrorAs(t, err, &no)
	assert.Equal(t, []string{"EUR", "USD"}, no.Currencies)
	price.Currency = "USD"
	assert.Equal(t, map[string]string{"Mia Chen": "100.00 USD", "dana@example.com": "0.00 USD", "Unassigned": "9.00 USD"}, drawn(items(t, s, logtest.Mia, price)))
	assert.Len(t, figure(t, s, logtest.Mia, price, logreport.Behind{}), 4, "without the one in euros")
}

// TestEachReaderReportsTheirOwnWorkItemsRealDB (#3739): from the projects they
// open now, with nothing for Leads only where they do not lead them all, and what
// they may not read is refused in the words for what is not there.
func TestEachReaderReportsTheirOwnWorkItemsRealDB(t *testing.T) {
	w, s := planned(t)
	assert.Equal(t, map[string]string{"olu@example.com": "1"}, drawn(items(t, s, logtest.Olu, logreport.Asked{})))
	assert.Equal(t, 6, items(t, s, logtest.Admin, logreport.Asked{}).Entries)

	refusal := func(who project.Actor, a logreport.Asked) *logreport.RefusedError {
		t.Helper()
		a.Log = logreport.WorkItems
		_, err := s.Read(ctx, who, a)
		var no *logreport.RefusedError
		require.ErrorAs(t, err, &no)
		_, err = s.Behind(ctx, who, a, logreport.Behind{}, worklog.Part{})
		require.ErrorAs(t, err, &no)
		_, err = s.File(ctx, who, a)
		require.ErrorAs(t, err, &no)
		return no
	}
	for part, a := range map[string][2]logreport.Asked{
		"show":    {{Show: "planning.agreed"}, {Show: "planning.none"}},
		"rows":    {{Rows: "attribute:planning.agreed"}, {Rows: "attribute:none.none"}},
		"columns": {{Columns: "project:planning.agreed"}, {Columns: "none"}},
		"project": {{Project: logtest.Harbor}, {Project: "prj_none"}},
	} {
		no := refusal(logtest.Mia, a[0])
		assert.True(t, no.Missing)
		assert.Equal(t, part, no.Part)
		assert.Equal(t, refusal(logtest.Mia, a[1]), no)
	}
	assert.Equal(t, "states is open, closed or any", refusal(logtest.Mia, logreport.Asked{States: "some"}).Msg)
	assert.Contains(t, refusal(logtest.Mia, logreport.Asked{Zone: "Nowhere/Here"}).Msg, "time zone")

	// Dana leads both her projects. Once she opens one she does not lead, what is
	// for Leads only is there for the ones she leads alone.
	agreed := logreport.Asked{Show: "planning.agreed"}
	assert.Equal(t, "90.00 USD", items(t, s, logtest.Dana, agreed).All.Total.Text)
	_, err := w.Projects.SetMember(ctx, logtest.Olu, logtest.Harbor, project.MemberInput{Email: logtest.Dana.Email, Role: project.RoleViewer}, nil)
	require.NoError(t, err)
	assert.True(t, refusal(logtest.Dana, agreed).Missing)
	agreed.Project = logtest.Website
	assert.Equal(t, "90.00 USD", items(t, s, logtest.Dana, agreed).All.Total.Text)

	// Who left the team has nothing of the project from then on.
	require.NoError(t, w.Projects.RemoveMember(ctx, logtest.Dana, logtest.Website, logtest.Mia.Email, ""))
	left := items(t, s, logtest.Mia, logreport.Asked{})
	assert.Zero(t, left.Entries)
	assert.NotContains(t, labelsOf(left.Choices.Dimensions), "Department")

	_, err = s.Read(ctx, logtest.Dana, logreport.Asked{Log: "time", States: "open"})
	require.Error(t, err)
}

// TestAReportOverWorkItemsAsAFileRealDB (#3739).
func TestAReportOverWorkItemsAsAFileRealDB(t *testing.T) {
	_, s := planned(t)
	read := func(who project.Actor) [][]string {
		f, err := s.File(ctx, who, logreport.Asked{Log: logreport.WorkItems, States: "any", Project: logtest.Website})
		require.NoError(t, err)
		rec := httptest.NewRecorder()
		csvcell.Serve(rec, httptest.NewRequest(http.MethodGet, "/", http.NoBody), f.Name, f.Columns, func(line csvcell.Line) error { return f.Lines(ctx, line) })
		rows, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
		require.NoError(t, err)
		return rows
	}
	rows := read(logtest.Mia)
	assert.Equal(t, "Number,Title,Project,Epic,State,Assignee,Due,Created,Closed,Department,Urgent,Estimate,Estimate (minutes),Price,Price (currency),Tags", strings.Join(rows[0], ","))
	require.Len(t, rows, 7)
	today := time.Now().UTC().Format(time.DateOnly)
	byTitle := map[string][]string{}
	for _, r := range rows[1:] {
		byTitle[r[1]] = r
	}
	assert.Equal(t, []string{"Website", "Launch", "To Do", "Mia Chen", "", today, "", "Web", "Yes", "1h 30m", "90", "100.00", "USD", "one; two"}, byTitle["Build the page"][2:])
	assert.Equal(t, []string{"Closed", "noor@example.com", "", today, today, "Stores", "", "", "", "", "", ""}, byTitle["Sign the contract"][4:])
	assert.NotNil(t, byTitle["'=Write the text"], "no cell runs as a formula")
	assert.Equal(t, strings.Repeat(",", 6), strings.Join(byTitle["Stock the shop"][9:], ","), "the group is off in Shop")
	assert.Contains(t, read(logtest.Dana)[0], "Agreed")
}

// manyItems is 300 projects with 50,000 work items of 80 people, each with a
// department and an estimate.
var manyItems = []string{
	`INSERT INTO projects (id, name, created_by, parent_id) SELECT 'prj_' || i, 'Project ' || i, 'test', CASE WHEN i % 3 = 0 THEN 'prj_' || i - 1 END FROM generate_series(1, 300) i`,
	`INSERT INTO project_members (project_id, email, role, added_by) SELECT 'prj_' || i, 'mia@example.com', 'member', 'test' FROM generate_series(1, 300) i WHERE i % 3 <> 1`,
	`INSERT INTO portal_knowledge_pages (id, title, body, project_id, work_kind, created_by, created_at)
	 SELECT 'w' || i, 'Work item number ' || i, repeat('What to do about delivery ' || i || '. ', 20), 'prj_' || i % 300 + 1, 'work_item', 'test', NOW() - i % 400 * INTERVAL '1 day' FROM generate_series(1, 50000) i`,
	`INSERT INTO project_work (page_id, project_id, kind, number, epic_id, rank)
	 SELECT 'w' || i, 'prj_' || i % 300 + 1, 'work_item', i + 10, (SELECT e.page_id FROM project_work e WHERE e.project_id = 'prj_' || i % 300 + 1 AND e.kind = 'epic' LIMIT 1), i FROM generate_series(1, 50000) i`,
	`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value, set_at)
	 SELECT 's' || i, 'knowledge_page', 'w' || i, 'atr_work_state', (ARRAY['ato_work_backlog', 'ato_work_todo', 'ato_work_blocked', 'ato_work_closed'])[i % 4 + 1], NOW() - i % 60 * INTERVAL '1 day' FROM generate_series(1, 50000) i`,
	`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value)
	 SELECT 'a' || i, 'knowledge_page', 'w' || i, 'atr_work_assignee', 'p' || i % 81 || '@example.com' FROM generate_series(1, 50000) i WHERE i % 81 > 0`,
	`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value)
	 SELECT 'v' || i, 'work_item', 'w' || i, a.id, o.id FROM generate_series(1, 50000) i, attributes a, LATERAL (SELECT id FROM attribute_options WHERE attribute_id = a.id ORDER BY id LIMIT 1 OFFSET i % 2) o WHERE a.key = 'department'`,
	`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, number_value)
	 SELECT 'n' || i, 'work_item', 'w' || i, a.id, i % 500 FROM generate_series(1, 50000) i, attributes a WHERE a.key = 'estimate'`,
}

// TestAReportOverFiftyThousandWorkItemsRealDB (#3739) answers in two seconds,
// before the tables are analyzed and after, for the figures, one figure's items
// and what can be chosen.
func TestAReportOverFiftyThousandWorkItemsRealDB(t *testing.T) {
	w, s := planned(t)
	for _, stmt := range manyItems {
		_, err := w.DB.ExecContext(ctx, stmt)
		require.NoError(t, err)
	}
	_, err := w.DB.ExecContext(ctx, `UPDATE attribute_groups SET every_work_item = TRUE WHERE key = 'planning'`)
	require.NoError(t, err)
	for _, analyzed := range []bool{false, true} {
		if analyzed {
			_, err := w.DB.ExecContext(ctx, "ANALYZE")
			require.NoError(t, err)
		}
		for _, who := range []project.Actor{logtest.Admin, logtest.Mia} {
			for name, a := range map[string]logreport.Asked{
				"open, by department and state": {Rows: "attribute:planning.department", Columns: "state"},
				"any, by person and month":      {States: "any", Rows: "person", Columns: "created_month"},
				"estimate, by project of any":   {States: "any", Show: "planning.estimate", Rows: "project", Columns: "attribute:planning.department"},
				"closed, by week":               {States: "closed", Rows: "closed_week", Columns: "project:account.region"},
			} {
				a.Log = logreport.WorkItems
				said := fmt.Sprintf("%s, %s, analyzed %t", name, who.Email, analyzed)
				testdb.Within(t, 2*time.Second, said, func() error { _, err := s.Read(ctx, who, a); return err })
				testdb.Within(t, 2*time.Second, said+", behind", func() error {
					_, err := s.Behind(ctx, who, a, logreport.Behind{Row: new("")}, worklog.Part{})
					return err
				})
			}
		}
	}
	assert.Equal(t, 50007, items(t, s, logtest.Admin, logreport.Asked{States: "any"}).Entries)
}

// TestAnItemsPageSaysItemsRealDB (#3739): the answer has items and no entries,
// also when there is none.
func TestAnItemsPageSaysItemsRealDB(t *testing.T) {
	_, s := planned(t)
	page, err := s.Behind(ctx, logtest.Vic, logreport.Asked{Log: logreport.WorkItems}, logreport.Behind{Row: new("nobody@example.com")}, worklog.Part{})
	require.NoError(t, err)
	raw, err := json.Marshal(page)
	require.NoError(t, err)
	assert.JSONEq(t, `{"items":[],"total":0}`, string(raw))
	_, err = s.Behind(ctx, logtest.Vic, logreport.Asked{Log: logreport.WorkItems}, logreport.Behind{Column: new("")}, worklog.Part{})
	require.Error(t, err)
}
