//go:build integration

package worklist

import (
	"context"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
)

// inside is a project of Priya's below another.
func (w *world) inside(id, name, parent string) {
	w.t.Helper()
	require.NoError(w.t, projectstore.New(w.db).Insert(context.Background(),
		&project.Project{ID: id, Name: name, Status: project.StatusActive, ParentID: parent}, project.Member{Email: priya.Email, Role: project.RoleLead, AddedBy: priya.Email}))
}

func (w *world) summary(actor project.Actor, by, query string) *Summary {
	w.t.Helper()
	out, err := w.lists.Summarize(context.Background(), actor, Scope{}, by, words(w.t, query))
	require.NoError(w.t, err)
	return out
}

// headings are the groups of a page as "key count".
func headings(p *Page) []string {
	out := []string{}
	for _, g := range p.Groups {
		out = append(out, g.Key+" "+strconv.Itoa(g.Count))
	}
	return out
}

// TestAListIsGroupedRealDB (#3709): the headings of every page with their
// numbers, in the order of the rows, and the open items first under each.
func TestAListIsGroupedRealDB(t *testing.T) {
	w := newWorld(t)
	w.fill()
	w.inside("prj_h2", "Deliveries", "prj_h")
	w.add(workitem.ItemInput{Project: "prj_h2", Title: "Agree a window", State: "todo", Assignee: sam.Email, Due: "2026-12-28"})
	_, err := w.db.ExecContext(context.Background(), `INSERT INTO users (email, first_name, last_name, source) VALUES ($1, 'Zoe', 'Shah', 'test')`, priya.Email)
	require.NoError(t, err)

	open := "&f.state=backlog&f.state=todo&f.state=blocked"
	p := w.list(priya, Scope{}, "group=due&sort=due")
	assert.Equal(t, []string{"late 2", "today 1", "7d 1", "later 1", "closed 2"}, headings(p))
	assert.Equal(t, []string{"Pay the tills team", "Order the tills", "Test the tills", "Agree a window", "Print the signs", "Rent a van", "Buy a van"}, titles(p))

	p = w.list(priya, Scope{}, "group=project&sort=title&per_page=2"+open)
	assert.Equal(t, []Group{{Key: "prj_h", Label: "Harbor Street", Count: 3}, {Key: "prj_h2", Label: "Deliveries", Count: 1}, {Key: "prj_p", Label: "Payroll", Count: 1}}, p.Groups, "of every page, and a project inside another after it")
	assert.Equal(t, []string{"Order the tills", "Print the signs"}, titles(p))

	p = w.list(priya, Scope{}, "group=person&sort=due")
	assert.Equal(t, []Group{{Key: sam.Email, Label: sam.Email, Count: 2}, {Key: priya.Email, Label: "Zoe Shah", Count: 3}, {Count: 2}}, p.Groups, "by the name shown, nobody last")
	assert.Equal(t, []string{"Pay the tills team", "Test the tills", "Rent a van"}, titles(p)[2:5], "closed last under its heading")

	assert.Equal(t, []string{"blocked 1", "todo 3", "backlog 1", "closed 2"}, headings(w.list(priya, Scope{}, "group=state")))
	assert.Empty(t, w.list(priya, Scope{}, "").Groups)
	assert.Equal(t, []string{"prj_h 3", "prj_h2 1"}, headings(w.list(sam, Scope{}, "group=project"+open)), "none of the projects Sam is not on")
}

// TestClosedInKeepsEveryOpenItemRealDB (#3709).
func TestClosedInKeepsEveryOpenItemRealDB(t *testing.T) {
	w := newWorld(t)
	w.fill()
	_, err := w.db.ExecContext(context.Background(), `UPDATE item_attribute_values v SET set_at = $1 FROM portal_knowledge_pages p
		WHERE p.id = v.item_id AND p.title IN ('Buy a van', 'Order the tills') AND v.attribute_id = 'atr_work_state'`, time.Now().AddDate(0, 0, -40))
	require.NoError(t, err)
	w.lists.Now = time.Now
	in := Scope{Project: "prj_h"}
	p := w.list(sam, in, "closed_in=14d&sort=due")
	assert.Equal(t, []string{"Order the tills", "Test the tills", "Print the signs", "Rent a van"}, titles(p))
	assert.Equal(t, 1, counts(p, "state")["closed"])
	assert.Equal(t, 5, w.list(sam, in, "closed_in=60d").Total)
	for _, bad := range []string{"closed_in=soon", "group=epic"} {
		_, err := w.lists.List(context.Background(), sam, in, words(t, bad))
		require.ErrorAs(t, err, new(*listquery.RefusedError), bad)
	}
}

// numbers are a Tally's, each with the filters the page opens it with.
func numbers(n Tally) map[string]int {
	open := "f.state=backlog&f.state=todo&f.state=blocked"
	return map[string]int{
		open: n.Open, "f.state=backlog": n.Backlog, "f.state=todo": n.Todo, "f.state=blocked": n.Blocked, "f.due=late&" + open: n.Late, "f.state=closed": n.Closed,
	}
}

// TestEachNumberIsTheItemsBehindItRealDB (#3709): of every row of both
// summaries and of the total, for someone on every project and on one.
func TestEachNumberIsTheItemsBehindItRealDB(t *testing.T) {
	w := newWorld(t)
	w.fill()
	w.inside("prj_h2", "Deliveries", "prj_h")
	w.add(workitem.ItemInput{Project: "prj_h2", Title: "Agree a window", State: "todo", Assignee: sam.Email, Due: "2026-12-01"})
	for _, actor := range []project.Actor{priya, sam} {
		for by, narrow := range map[string]string{person: "&closed_in=14d", byProject: "&closed_in=14d&q=tills"} {
			sum := w.summary(actor, by, narrow[1:])
			require.NotEmpty(t, sum.Rows)
			for _, r := range sum.Rows {
				for query, n := range numbers(r.Tally) {
					query += "&f." + by + "=" + url.QueryEscape(r.Key) + narrow
					assert.Equal(t, n, w.list(actor, Scope{}, query).Total, "%s: %s", actor.Email, query)
				}
			}
			for query, n := range numbers(sum.Total) {
				assert.Equal(t, n, w.list(actor, Scope{}, query+narrow).Total, "%s, total: %s", actor.Email, query)
			}
		}
	}
}

// TestASummaryHoldsWhatItsReaderOpensRealDB (#3709).
func TestASummaryHoldsWhatItsReaderOpensRealDB(t *testing.T) {
	w := newWorld(t)
	w.fill()
	w.inside("prj_h2", "Deliveries", "prj_h")
	w.inside("prj_p2", "Overtime", "prj_p")
	w.add(workitem.ItemInput{Project: "prj_h2", Title: "Agree a window", State: "todo"})
	w.add(workitem.ItemInput{Project: "prj_p2", Title: "Count the hours", State: "todo", Assignee: priya.Email})

	assert.Equal(t, []SummaryRow{
		{Key: "prj_h", Name: "Harbor Street", Tally: Tally{Open: 3, Backlog: 1, Todo: 1, Blocked: 1, Late: 1, Closed: 2}},
		{Key: "prj_h2", Name: "Deliveries", Parent: "prj_h", Tally: Tally{Open: 1, Todo: 1}},
		{Key: "prj_p", Name: "Payroll", Tally: Tally{Open: 1, Todo: 1, Late: 1}},
		{Key: "prj_p2", Name: "Overtime", Parent: "prj_p", Tally: Tally{Open: 1, Todo: 1}},
	}, w.summary(priya, byProject, "").Rows)
	_, err := w.work.Projects.(*project.Service).SetMember(context.Background(), priya, "prj_p2", project.MemberInput{Email: sam.Email, Role: project.RoleViewer}, nil)
	require.NoError(t, err)
	assert.Equal(t, SummaryRow{Key: "prj_p2", Name: "Overtime", Tally: Tally{Open: 1, Todo: 1}}, w.summary(sam, byProject, "").Rows[2], "the project above is not Sam's to know of")
	above := func(actor project.Actor, of string) string {
		page, err := w.lists.List(context.Background(), actor, Scope{}, words(t, "f.project="+of))
		require.NoError(t, err)
		return page.Projects[of].Parent
	}
	assert.Equal(t, "Payroll", above(priya, "prj_p2"))
	assert.Empty(t, above(sam, "prj_p2"), "nor in the list")
	assert.Empty(t, above(priya, "prj_p"))

	people := w.summary(sam, "", "")
	assert.Equal(t, person, people.By)
	assert.Equal(t, []SummaryRow{
		{Key: priya.Email, Name: priya.Email, Tally: Tally{Open: 2, Todo: 1, Blocked: 1, Closed: 1}},
		{Key: sam.Email, Name: sam.Email, Tally: Tally{Open: 1, Todo: 1, Late: 1}},
		{Tally: Tally{Open: 2, Backlog: 1, Todo: 1, Closed: 1}},
	}, people.Rows)
	assert.Equal(t, Tally{Open: 5, Backlog: 1, Todo: 3, Blocked: 1, Late: 1, Closed: 2}, people.Total)

	none := w.summary(project.Actor{Email: "other@example.com"}, person, "")
	assert.Equal(t, []SummaryRow{}, none.Rows)
	_, err = w.lists.Summarize(context.Background(), sam, Scope{}, "epic", nil)
	require.ErrorAs(t, err, new(*listquery.RefusedError))
	_, err = w.lists.Summarize(context.Background(), sam, Scope{Project: "prj_p"}, person, nil)
	require.ErrorIs(t, err, project.ErrNotFound)
	_, err = w.lists.Summarize(context.Background(), sam, Scope{}, person, words(t, "f.shade=red"))
	require.ErrorAs(t, err, new(*listquery.RefusedError))
}
