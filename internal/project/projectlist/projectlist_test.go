package projectlist

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/roster"
)

const (
	priya = "priya@example.com"
	zoe   = "zoe@example.com"
)

type summaries []project.Summary

func (s summaries) List(context.Context, project.Actor, project.ListFilter) ([]project.Summary, error) {
	return s, nil
}

// held is Attributes over what each project holds.
type held struct {
	defs   []attribute.Group
	groups map[string][]attribute.GroupView
}

func (h held) Definitions(context.Context, attribute.Who, string) ([]attribute.Group, error) {
	return h.defs, nil
}

func (h held) Views(context.Context, attribute.Who, string, []string) (map[string][]attribute.GroupView, error) {
	return h.groups, nil
}

func value(id, text string, v any) attribute.ValueView {
	return attribute.ValueView{ID: id, Text: text, Value: v}
}

func plan(views ...attribute.View) []attribute.GroupView {
	n := 0
	for i := range views {
		if views[i].Values == nil {
			views[i].Values = []attribute.ValueView{}
		}
		n += len(views[i].Values)
	}
	return []attribute.GroupView{{Key: "plan", Label: "Plan", Held: n, Attributes: views}}
}

func budget(id, amount, currency string) attribute.View {
	return attribute.View{Key: "budget", Values: []attribute.ValueView{value(id, amount+" "+currency, attribute.Amount{Amount: json.Number(amount), Currency: currency})}}
}

func phone(id, number string) attribute.View {
	return attribute.View{Key: "phone", Values: []attribute.ValueView{value(id, number, number)}}
}

func phase(key, label string) attribute.View {
	v := attribute.View{Key: "phase"}
	if key != "" {
		v.Values = []attribute.ValueView{value("atv_"+key, label, key)}
	}
	return v
}

func lister() *Lister {
	at := func(day int) time.Time { return time.Date(2026, 12, day, 9, 0, 0, 0, time.UTC) }
	list := summaries{
		{ID: "prj_open", Name: "Store openings", Status: "active", UpdatedAt: at(3), Role: "lead"},
		{ID: "prj_mill", Name: "Old Mill", ParentID: "prj_open", Status: "active", UpdatedAt: at(9), Role: "lead"},
		{ID: "prj_harbor", Name: "Harbor Street", ParentID: "prj_open", Description: "The new store at the harbor.", Status: "active", UpdatedAt: at(1), Role: "member"},
		{ID: "prj_survey", Name: "Customer survey", ParentID: "prj_secret", Status: "archived", UpdatedAt: at(5), Role: "viewer"},
	}
	line := func(email, persona, role string) project.Member {
		return project.Member{Email: email, Persona: persona, Role: role}
	}
	return &Lister{
		Projects: list, Now: func() time.Time { return at(24) },
		Facts: func(_ context.Context, ids []string, today string) (map[string]Fact, error) {
			if today != "2026-12-24" || len(ids) != 4 {
				return nil, assert.AnError
			}
			return map[string]Fact{
				"prj_open": {Key: "STO", Open: 3}, "prj_mill": {Parent: "prj_open", Key: "MIL"}, "prj_harbor": {Parent: "prj_open", Key: "HAR", Open: 11, Late: 2},
				"prj_survey": {Parent: "prj_secret", Key: "SUR", Open: 1, Late: 1}, "prj_secret": {Key: "SEC"},
			}, nil
		},
		Members: func(context.Context, []string) (map[string][]project.Member, error) {
			return map[string][]project.Member{
				"prj_open":   {line(priya, "", "lead"), line("", "analyst", "viewer")},
				"prj_harbor": {line(zoe, "", "lead"), line(priya, "", "member")},
				"prj_secret": {line(zoe, "", "lead")},
				"prj_survey": {line(priya, "", "viewer")},
			}, nil
		},
		People: func(context.Context) ([]roster.Person, error) {
			return []roster.Person{{Email: priya, Name: "Priya Shah"}, {Email: zoe, Name: "Zoe Lund", Personas: []string{"analyst"}}, {Email: "sam@example.com", Personas: []string{"analyst"}}}, nil
		},
		Attributes: held{
			defs: []attribute.Group{{Key: "plan", Label: "Plan", Attributes: []attribute.Attribute{
				{Key: "phase", Label: "Phase", Type: attribute.TypeChoice, Visibility: attribute.Readers},
				{Key: "budget", Label: "Budget", Type: attribute.TypeMoney, Visibility: attribute.Readers},
				{Key: "phone", Label: "Phone", Type: attribute.TypePhone, Visibility: attribute.Readers},
				{Key: "notes", Label: "Notes", Type: attribute.TypeLongText, Visibility: attribute.Readers},
			}}},
			groups: map[string][]attribute.GroupView{
				"prj_open":   plan(phase("build", "Build"), budget("atv_1", "240000.00", "USD"), phone("atv_p2", "+1 312 555 0178")),
				"prj_mill":   plan(phase("", ""), budget("atv_2", "58000.00", "USD"), phone("atv_p1", "+1 312 555 0178")),
				"prj_harbor": plan(phase("build", "Build"), budget("atv_3", "64000.00", "EUR")),
			},
		},
	}
}

func ask(t *testing.T, query string) *Page {
	t.Helper()
	page, err := lister().List(context.Background(), project.Actor{Email: priya}, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/list?"+query, http.NoBody))
	require.NoError(t, err)
	return page
}

func names(p *Page) []string {
	out := make([]string, 0, len(p.Items))
	for _, r := range p.Items {
		out = append(out, r.Name)
	}
	return out
}

func counted(p *Page, filter string) map[string]int {
	out := map[string]int{}
	for _, v := range p.Filters[filter] {
		out[v.Value] = v.Count
	}
	return out
}

// TestTheListStandsInTheOrderOfTheTree (#3315): each row carries its place, its
// Leads, its people and its work.
func TestTheListStandsInTheOrderOfTheTree(t *testing.T) {
	p := ask(t, "")
	assert.Equal(t, []string{"Customer survey", "Store openings", "Harbor Street", "Old Mill"}, names(p))
	assert.Equal(t, map[string]int{"active": 3, "archived": 1}, counted(p, "status"))
	assert.Equal(t, 4, p.All)

	survey, open, harbor, mill := p.Items[0], p.Items[1], p.Items[2], p.Items[3]
	assert.True(t, survey.ParentHidden)
	assert.Empty(t, survey.ParentID, "not even its id")
	assert.Equal(t, 1, survey.Depth)
	assert.Equal(t, []Lead{{Email: zoe, Name: "Zoe Lund", Inherited: true}}, survey.Leads, "a Lead of a project above is one, and which project is not said")
	assert.Zero(t, open.Level)
	assert.Equal(t, 3, open.People)
	assert.Equal(t, []Above{{ID: "prj_open", Name: "Store openings"}}, harbor.Path)
	assert.Equal(t, []Lead{{Email: zoe, Name: "Zoe Lund"}}, harbor.Leads)
	assert.Equal(t, []any{"HAR", 11, 2, 3}, []any{harbor.Key, harbor.Open, harbor.Late, harbor.People})
	assert.Equal(t, []Lead{{Email: priya, Name: "Priya Shah", From: "Store openings", Inherited: true}}, mill.Leads)
}

// TestTheListIsNarrowed (#3315): by each filter, by the words of a search and
// by what a project holds.
func TestTheListIsNarrowed(t *testing.T) {
	for query, want := range map[string][]string{
		"f.status=active&f.late=yes":                      {"Harbor Street"},
		"f.role=lead&f.role=viewer":                       {"Customer survey", "Store openings", "Old Mill"},
		"f.led=" + url.QueryEscape(zoe):                   {"Customer survey", "Harbor Street"},
		"f.parent=":                                       {"Store openings"},
		"f.parent=hidden":                                 {"Customer survey"},
		"f.parent=prj_open&sort=updated":                  {"Harbor Street", "Old Mill"},
		"q=zoe+harbor":                                    {"Harbor Street"},
		"q=555":                                           {"Store openings", "Old Mill"},
		"f.a:plan.phase=build":                            {"Store openings", "Harbor Street"},
		"f.a:plan.phase=":                                 {"Old Mill"},
		"f.a:plan.budget=50000..100000":                   {"Harbor Street", "Old Mill"},
		"f.a:plan.budget=50000..100000..USD":              {"Old Mill"},
		"f.a:plan.budget=100000..":                        {"Store openings"},
		"f.a:plan.budget=x..y":                            {},
		"f.a:plan.phone=atv_p2":                           {"Store openings", "Old Mill"},
		"sort=-a:plan.budget&f.a:plan.budget=0..":         {"Store openings", "Harbor Street", "Old Mill"},
		"sort=-late&f.status=active&f.parent=prj_open":    {"Harbor Street", "Old Mill"},
		"f.a:plan.gone=1&sort=a:plan.gone&f.a:other.x=1":  {"Customer survey", "Store openings", "Harbor Street", "Old Mill"},
		"per_page=1&page=2":                               {"Store openings"},
		"sort=people&f.status=archived&f.status=nonsense": {"Customer survey"},
		"sort=a:plan.budget":                              {"Old Mill", "Harbor Street", "Store openings", "Customer survey"},
		"sort=-a:plan.budget":                             {"Store openings", "Harbor Street", "Old Mill", "Customer survey"},
		"sort=a:plan.phase":                               {"Store openings", "Harbor Street", "Customer survey", "Old Mill"},
		"sort=name":                                       {"Customer survey", "Harbor Street", "Old Mill", "Store openings"},
		"sort=led":                                        {"Store openings", "Old Mill", "Customer survey", "Harbor Street"},
		"sort=-role":                                      {"Customer survey", "Harbor Street", "Store openings", "Old Mill"},
		"sort=-open":                                      {"Harbor Street", "Store openings", "Customer survey", "Old Mill"},
		"sort=key":                                        {"Harbor Street", "Old Mill", "Store openings", "Customer survey"},
		"sort=-purpose":                                   {"Harbor Street", "Customer survey", "Store openings", "Old Mill"},
	} {
		assert.Equal(t, want, names(ask(t, query)), query)
	}
	p := ask(t, "f.a:plan.gone=1&f.a:other.x=1")
	assert.Equal(t, []string{"a:other.x", "a:plan.gone"}, p.Removed)
	_, err := lister().List(context.Background(), project.Actor{Email: priya}, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/list?f.color=red", http.NoBody))
	require.ErrorAs(t, err, new(*listquery.RefusedError))
}

// TestTheAttributesOfTheList (#3315): what a filter offers has the words a
// person reads, and a phone number is named by an id, never in an address.
func TestTheAttributesOfTheList(t *testing.T) {
	p := ask(t, "")
	require.Len(t, p.Attributes, 3, "a long text is no filter")
	assert.Equal(t, []any{"a:plan.phase", "Phase", "Plan", 2}, []any{p.Attributes[0].Name, p.Attributes[0].Label, p.Attributes[0].Group, p.Attributes[0].Held})
	assert.True(t, p.Attributes[1].Range)
	assert.Equal(t, []listquery.Value{{Value: "build", Label: "Build", Count: 2}, {Value: "", Count: 1}}, p.Filters["a:plan.phase"])
	assert.Equal(t, []listquery.Value{{Value: "", Count: 0}}[:0], filled(p.Filters["a:plan.notes"]))
	phones := filled(p.Filters["a:plan.phone"])
	require.Len(t, phones, 1)
	assert.Equal(t, listquery.Value{Value: "atv_p1", Label: "+1 312 555 0178", Count: 2}, phones[0])
	raw, err := json.Marshal(p)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"removed_filters":[]`)
}

func filled(list []listquery.Value) []listquery.Value {
	out := []listquery.Value{}
	for _, v := range list {
		if v.Value != "" {
			out = append(out, v)
		}
	}
	return out
}

// TestAnAdministratorOffTheTeamIsNamedSo (#3315).
func TestAnAdministratorOffTheTeamIsNamedSo(t *testing.T) {
	l := lister()
	list, _ := l.Projects.(summaries)
	list[0].Role = ""
	page, err := l.List(context.Background(), project.Actor{Email: "root@example.com", Admin: true}, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/list?f.role=admin", http.NoBody))
	require.NoError(t, err)
	assert.Equal(t, []string{"Store openings"}, names(page))
}

// TestTheListByWhenItWasOpened (#3663): the last opened first, then those the
// reader never opened with the last changed first, whichever way it is turned.
func TestTheListByWhenItWasOpened(t *testing.T) {
	at := func(hour int) time.Time { return time.Date(2026, 12, 24, hour, 0, 0, 0, time.UTC) }
	l := lister()
	asked := 0
	l.Opened = func(_ context.Context, a project.Actor) (map[string]time.Time, error) {
		asked++
		assert.Equal(t, priya, a.Email)
		return map[string]time.Time{"prj_harbor": at(9), "prj_open": at(7), "prj_secret": at(11)}, nil
	}
	list := func(query string) []string {
		page, err := l.List(t.Context(), project.Actor{Email: priya}, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/list?"+query, http.NoBody))
		require.NoError(t, err)
		return names(page)
	}
	assert.Equal(t, []string{"Harbor Street", "Store openings", "Old Mill", "Customer survey"}, list("sort=-opened"))
	assert.Equal(t, []string{"Store openings", "Harbor Street", "Old Mill", "Customer survey"}, list("sort=opened"))
	assert.Equal(t, []string{"Harbor Street", "Store openings"}, list("sort=-opened&f.status=active&per_page=2"), "ordered before the page is cut")
	assert.Equal(t, 3, asked)
	list("sort=name")
	assert.Equal(t, 3, asked, "read for this order alone")

	l.Opened = func(context.Context, project.Actor) (map[string]time.Time, error) { return nil, assert.AnError }
	_, err := l.List(t.Context(), project.Actor{Email: priya}, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/list?sort=-opened", http.NoBody))
	require.ErrorIs(t, err, assert.AnError)
}
