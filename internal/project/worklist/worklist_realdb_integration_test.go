//go:build integration

package worklist

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attrstore"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/workarchive"
	"github.com/txn2/mcp-data-platform/internal/project/workattr"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

var (
	priya = project.Actor{Email: "priya@example.com"}
	sam   = project.Actor{Email: "sam@example.com"}
	now   = time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
)

type world struct {
	t     *testing.T
	db    *sql.DB
	dsn   string
	work  *workitem.Service
	lists *Service
}

// newWorld is Harbor Street, which Priya leads and Sam reads, and Payroll, which
// is Priya's alone.
func newWorld(t *testing.T) *world {
	t.Helper()
	db, dsn := testdb.NewWithDSN(t)
	ctx := context.Background()
	store := projectstore.New(db)
	svc := &project.Service{Repo: store}
	clock := func() time.Time { return now }
	w := &world{t: t, db: db, dsn: dsn, work: &workitem.Service{DB: db, Projects: svc, Now: clock, Team: func(context.Context, string, string) bool { return true }}}
	w.lists = &Service{DB: db, Work: w.work, Now: clock}
	for id, name := range map[string]string{"prj_h": "Harbor Street", "prj_p": "Payroll"} {
		require.NoError(t, store.Insert(ctx, &project.Project{ID: id, Name: name, Status: project.StatusActive}, project.Member{Email: priya.Email, Role: project.RoleLead, AddedBy: priya.Email}))
	}
	_, err := svc.SetMember(ctx, priya, "prj_h", project.MemberInput{Email: sam.Email, Role: project.RoleViewer}, nil)
	require.NoError(t, err)
	return w
}

func (w *world) add(in workitem.ItemInput) *workitem.Item {
	w.t.Helper()
	if in.Project == "" {
		in.Project = "prj_h"
	}
	it, err := w.work.CreateItem(context.Background(), priya, in)
	require.NoError(w.t, err)
	return it
}

func (w *world) list(actor project.Actor, in Scope, query string) *Page {
	w.t.Helper()
	p, err := w.lists.List(context.Background(), actor, in, words(w.t, query))
	require.NoError(w.t, err, query)
	return p
}

// words is a query string as a page sends it.
func words(t *testing.T, query string) url.Values {
	t.Helper()
	v, err := url.ParseQuery(query)
	require.NoError(t, err)
	return v
}

func titles(p *Page) []string {
	out := []string{}
	for _, it := range p.Items {
		out = append(out, it.Title)
	}
	return out
}

func counts(p *Page, filter string) map[string]int {
	out := map[string]int{}
	for _, v := range p.Filters[filter] {
		out[v.Value] = v.Count
	}
	return out
}

func (w *world) fill() (tills *workitem.Item) {
	tills = w.add(workitem.ItemInput{Title: "Order the tills", State: "todo", Assignee: sam.Email, Due: "2026-12-20"})
	w.add(workitem.ItemInput{Title: "Test the tills", State: "blocked", BlockedBy: tills.ID, Assignee: priya.Email, Due: "2026-12-24"})
	w.add(workitem.ItemInput{Title: "Print the signs", Text: "With the new logo.", Due: "2027-01-10"})
	w.add(workitem.ItemInput{Title: "Rent a van", State: "closed", Outcome: "done", Assignee: priya.Email, Due: "2026-12-01"})
	w.add(workitem.ItemInput{Title: "Buy a van", State: "closed", Outcome: "dropped"})
	w.add(workitem.ItemInput{Project: "prj_p", Title: "Pay the tills team", State: "todo", Assignee: priya.Email, Due: "2026-12-01"})
	return tills
}

// TestAProjectsWorkIsListedRealDB (#3318, #3319).
func TestAProjectsWorkIsListedRealDB(t *testing.T) {
	w := newWorld(t)
	tills := w.fill()
	in := Scope{Project: "prj_h"}
	p := w.list(sam, in, "")
	assert.Equal(t, []string{"Test the tills", "Order the tills", "Print the signs", "Rent a van", "Buy a van"}, titles(p))
	assert.Equal(t, []int{5, 5}, []int{p.Total, p.All})
	assert.Equal(t, map[string]int{"backlog": 1, "todo": 1, "blocked": 1, "closed": 2}, counts(p, "state"))
	assert.Equal(t, map[string]int{"late": 1, "today": 1, "7d": 1, "30d": 2, "none": 1}, counts(p, "due"))
	assert.Equal(t, map[string]int{sam.Email: 1, priya.Email: 2, "": 2}, counts(p, "person"))
	assert.Equal(t, map[string]Place{"prj_h": {Name: "Harbor Street", Status: "active"}}, p.Projects)
	assert.Equal(t, tills.Reference, p.Items[0].BlockedBy.Reference)

	_, err := w.db.ExecContext(context.Background(), `INSERT INTO portal_threads (id, kind, target_type, knowledge_page_id, author_id, author_email, title) VALUES ('thr_1', 'comment', 'knowledge_page', $1, 'p', $2, 'Ask Marcus')`, tills.ID, priya.Email)
	require.NoError(t, err)
	_, err = w.db.ExecContext(context.Background(), `INSERT INTO users (email, first_name, last_name, source) VALUES ($1, 'Zoe', 'Shah', 'test'), ($2, 'Ada', 'Ortiz', 'test')`, priya.Email, sam.Email)
	require.NoError(t, err)
	assert.Equal(t, "Order the tills", titles(w.list(sam, in, "sort=person"))[0], "by the name shown, not the address")
	for query, want := range map[string][]string{
		"f.person=me":                          {"Order the tills"},
		"f.person=":                            {"Print the signs", "Buy a van"},
		"f.due=late&f.due=today":               {"Test the tills", "Order the tills"},
		"f.due=30d&sort=-due":                  {"Print the signs", "Test the tills"},
		"q=tills&f.state=todo&f.state=blocked": {"Test the tills", "Order the tills"},
		"q=" + tills.Reference:                 {"Order the tills"},
		"q=logo":                               {"Print the signs"},
		"q=marcus":                             {"Order the tills"},
		"q=100%25":                             {},
		"f.outcome=dropped":                    {"Buy a van"},
		"f.closed=14d&sort=title":              {"Buy a van", "Rent a van"},
		"sort=due&per_page=2&page=2":           {"Test the tills", "Print the signs"},
		"f.epic=" + url.QueryEscape(tills.Epic) + "&q=van": {"Rent a van", "Buy a van"},
		"f.epic=kp_none": {},
	} {
		assert.Equal(t, want, titles(w.list(sam, in, query)), query)
	}
	for _, bad := range []string{"f.due=soon", "sort=rank", "f.project=prj_p"} {
		_, err := w.lists.List(context.Background(), sam, in, words(t, bad))
		require.ErrorAs(t, err, new(*listquery.RefusedError), bad)
	}
	may := w.list(priya, in, "").Projects["prj_h"]
	assert.True(t, may.CanWrite && may.CanArchive)
}

// TestSomeoneNotOnAProjectSeesAndCountsNoneOfItsWorkRealDB (#3329).
func TestSomeoneNotOnAProjectSeesAndCountsNoneOfItsWorkRealDB(t *testing.T) {
	w := newWorld(t)
	w.fill()
	_, err := w.lists.List(context.Background(), sam, Scope{Project: "prj_p"}, url.Values{})
	require.ErrorIs(t, err, project.ErrNotFound)
	p := w.list(sam, Scope{}, "q=tills&f.project=prj_p&f.project=prj_h")
	assert.Equal(t, []int{2, 5}, []int{p.Total, p.All})
	assert.Equal(t, []listquery.Value{{Value: "prj_h", Label: "Harbor Street", Count: 2}, {Value: "prj_p"}}, p.Filters["project"], "the id Sam sent, without a name and with nothing in it")
	none := w.list(project.Actor{Email: "other@example.com"}, Scope{}, "")
	assert.Equal(t, []int{0, 0}, []int{none.Total, none.All})
	assert.Empty(t, none.Filters["person"])

	mine := w.list(priya, Scope{}, "f.person=me&f.state=todo&f.state=blocked&f.state=backlog&sort=due")
	assert.Equal(t, []string{"Pay the tills team", "Test the tills"}, titles(mine))
	assert.Equal(t, map[string]int{"late": 1, "today": 1, "7d": 1, "30d": 1, "none": 0}, counts(mine, "due"))
	assert.Equal(t, []string{"Pay the tills team"}, titles(w.list(priya, Scope{}, "q=payroll")), "the name of the project is searched")
	assert.Equal(t, []string{"Rent a van"}, titles(w.list(priya, Scope{}, "f.person=me&f.state=closed&f.closed=14d")))
}

// TestTheArchiveIsListedRealDB (#3318): several epics, people and outcomes at
// once, and only what is in it.
func TestTheArchiveIsListedRealDB(t *testing.T) {
	w := newWorld(t)
	w.fill()
	ids := []string{}
	for _, it := range w.list(priya, Scope{Project: "prj_h"}, "f.outcome=done&f.outcome=dropped&f.outcome=backlog&f.state=closed&f.state=backlog").Items {
		ids = append(ids, it.ID)
	}
	_, err := (&workarchive.Service{DB: w.db, Work: w.work}).Archive(context.Background(), priya, ids, "prj_h")
	require.NoError(t, err)
	in := Scope{Project: "prj_h", Archived: true}
	p := w.list(sam, in, "f.outcome=done&f.outcome=backlog&f.person=&f.person="+url.QueryEscape(priya.Email)+"&sort=title&f.archived=24h")
	assert.Equal(t, []string{"Print the signs", "Rent a van"}, titles(p))
	assert.NotNil(t, p.Items[0].ArchivedAt)
	assert.Equal(t, 3, p.All)
	assert.Equal(t, map[string]int{"done": 1, "dropped": 1, "backlog": 1}, counts(p, "outcome"))
	assert.Equal(t, 2, w.list(sam, Scope{Project: "prj_h"}, "").All, "what is left on the board")
}

// TestListByAttributesRealDB (#3711): a filter by an attribute narrows the list
// and the numbers beside every other filter alike, and one that is refused
// lists nothing.
func TestListByAttributesRealDB(t *testing.T) {
	w := newWorld(t)
	attrs := &attribute.Service{Repo: attrstore.New(w.db), Access: everyone{}}
	w.work.Attributes = &workattr.Service{Attributes: attrs}
	_, err := attrs.SaveGroup(t.Context(), attribute.Who{Admin: true}, attribute.Group{Label: "Planning", Kinds: []string{"work_item"}, EveryWorkItem: true}, true)
	require.NoError(t, err)
	_, err = attrs.SaveConfirmed(t.Context(), attribute.Who{Admin: true}, "planning", attribute.Attribute{Label: "Priority", Type: attribute.TypeText, ShowInLists: true}, nil)
	require.NoError(t, err)
	w.add(workitem.ItemInput{Title: "One", State: "todo", Attributes: json.RawMessage(`{"planning":{"priority":"High"}}`)})
	w.add(workitem.ItemInput{Title: "Two", State: "todo"})
	ask := func(attr string) (*Page, error) {
		return w.lists.List(t.Context(), sam, Scope{Project: "prj_h"}, url.Values{"attr": {attr}})
	}
	p, err := ask("planning.priority:is:high")
	require.NoError(t, err)
	assert.Equal(t, []int{1, 1}, []int{p.Total, p.All})
	require.Len(t, p.Items, 1)
	assert.Equal(t, []string{"High"}, p.Items[0].Shown[0].Values)
	for _, v := range p.Filters["state"] {
		if v.Value == "todo" {
			assert.Equal(t, 1, v.Count)
		}
	}
	_, err = ask("planning.nothing:set:")
	var refused *attribute.RefusedError
	require.ErrorAs(t, err, &refused)
}

// everyone manages every item.
type everyone struct{}

func (everyone) Levels(_ context.Context, _ attribute.Who, _ string, ids []string) (map[string]attribute.Level, error) {
	out := map[string]attribute.Level{}
	for _, id := range ids {
		out[id] = attribute.Manage
	}
	return out, nil
}

func (everyone) Every(context.Context, string) ([]string, error) { return nil, nil }
