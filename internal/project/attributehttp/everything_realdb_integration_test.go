//go:build integration

package attributehttp

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attributetest"
	"github.com/txn2/mcp-data-platform/internal/attribute/attrstore"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/work"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// shelf resolves the items named to it, for everybody but the outsider.
type shelf struct{}

func (shelf) Resolve(_ context.Context, who project.Actor, kind string, ids []string) (map[string]project.Item, error) {
	out := map[string]project.Item{}
	for _, id := range ids {
		if id != "secret-plans" || who.Email == lead {
			out[id] = project.Item{Kind: kind, ID: id, Name: "Item " + id, Facts: map[string]any{"owner": "zoe@example.com", "updated_at": time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}}
		}
	}
	return out, nil
}

// realServer is Harbor Street with the code OPS-4120 and Old Mill with
// OPS-4121, both the Lead's, and Tills below Harbor Street. The member is on
// Harbor Street.
func realServer(t *testing.T) (s server, tills *workitem.Item) {
	t.Helper()
	db, ctx := testdb.New(t), context.Background()
	store := projectstore.New(db)
	svc := &project.Service{Repo: store, Items: shelf{}}
	attributes := &attribute.Service{Repo: attrstore.New(db), Access: byRole{svc}}
	attributetest.Define(t, attributes)
	svc.Attributes = attributes
	who := project.Actor{Email: lead}
	for _, p := range []project.Project{{ID: "prj_h", Name: "Harbor Street"}, {ID: "prj_t", Name: "Tills", ParentID: "prj_h"}, {ID: "prj_m", Name: "Old Mill"}} {
		p.Status = project.StatusActive
		require.NoError(t, store.Insert(ctx, &p, project.Member{Email: lead, Role: project.RoleLead, AddedBy: lead}))
	}
	_, err := svc.SetMember(ctx, who, "prj_h", project.MemberInput{Email: member, Role: project.RoleMember}, nil)
	require.NoError(t, err)
	for id, code := range map[string]string{"prj_h": "OPS-4120", "prj_m": "OPS-4121"} {
		require.NoError(t, attributes.Set(ctx, attribute.Who(who), attribute.KindProject, id, attribute.Edit{AddGroup: "client-project", Attributes: []byte(`{"client-project":{"billing-code":"` + code + `"}}`)}))
	}
	for _, l := range [][3]string{{"prj_h", "site", "store-numbers"}, {"prj_h", "asset", "secret-plans"}, {"prj_t", "connection", "till-system"}, {"prj_m", "site", "mill"}} {
		require.NoError(t, svc.Link(ctx, who, l[0], l[1], l[2]))
	}
	items := &workitem.Service{DB: db, Projects: svc, Now: time.Now, Team: func(context.Context, string, string) bool { return true }}
	tills, err = items.CreateItem(ctx, who, workitem.ItemInput{Project: "prj_h", Title: "Order the tills", Assignee: member})
	require.NoError(t, err)
	api := &API{
		Attributes: attributes, Work: &work.Finder{Projects: svc, Attributes: attributes, DB: db},
		Actor: func(r *http.Request) (project.Actor, bool) { return project.Actor{Email: r.Header.Get("X-Who")}, true },
	}
	mux := http.NewServeMux()
	api.Register(mux, func(h http.Handler) http.Handler { return h }, nil)
	return server{t: t, mux: mux}, tills
}

func namesOf(p ValuePage) []string {
	out := []string{}
	for _, r := range p.Items {
		out = append(out, r.Kind+" "+r.Name)
	}
	return out
}

const harbor = portal + "attribute-work/list?attr=client-project.billing-code:is:OPS-4120"

// TestEverythingWithAValueIsAListRealDB (#3330).
func TestEverythingWithAValueIsAListRealDB(t *testing.T) {
	s, tills := realServer(t)
	var p ValuePage
	s.read(lead, http.MethodGet, harbor+"&each=50", "", &p)
	assert.Equal(t, []string{"project Tills", "project Harbor Street", "epic Ongoing work", "epic Ongoing work", "work_item Order the tills", "site Item store-numbers", "asset Item secret-plans", "connection Item till-system"}, namesOf(p))
	assert.Equal(t, []int{8, 8, 3}, []int{p.Total, p.All, p.Below})
	assert.Equal(t, []Looked{{Attribute: "client-project.billing-code", Label: "Billing code", Text: "OPS-4120"}}, p.Values)
	assert.Equal(t, lead, p.Items[0].Facts["owner"], "the owner of a project is its Lead")
	assert.NotEmpty(t, p.Items[0].Facts["updated_at"])
	assert.True(t, p.Items[0].Below)
	assert.Equal(t, "Harbor Street", p.Items[0].Reasons[0].ProjectName)
	assert.Equal(t, member, p.Items[4].Facts["owner"])
	assert.Equal(t, "/portal/projects/prj_h/work/"+tills.Reference, p.Items[4].Path)

	for query, want := range map[string][]string{
		"&sub_projects=false&f.kind=connection&f.kind=project": {"project Harbor Street"},
		"&f.kind=site&f.kind=asset&sort=name":                  {"asset Item secret-plans", "site Item store-numbers"},
		"&q=order":                                             {"work_item Order the tills"},
		"&q=tills&sort=-name":                                  {"project Tills", "work_item Order the tills", "epic Ongoing work", "connection Item till-system"},
		"&sort=owner&per_page=2":                               {"project Tills", "project Harbor Street"},
	} {
		s.read(lead, http.MethodGet, harbor+query, "", &p)
		assert.Equal(t, want, namesOf(p), query)
	}
	code, _ := s.do(lead, http.MethodGet, harbor+"&sort=size", "")
	assert.Equal(t, http.StatusBadRequest, code)
	code, _ = s.do(lead, http.MethodGet, portal+"attribute-work/list", "")
	assert.Equal(t, http.StatusBadRequest, code)
}

// TestAValueShowsAndCountsOnlyWhatOneOpensRealDB (#3330): in the list and in
// the values in use.
func TestAValueShowsAndCountsOnlyWhatOneOpensRealDB(t *testing.T) {
	s, _ := realServer(t)
	var p ValuePage
	s.read(member, http.MethodGet, harbor, "", &p)
	assert.NotContains(t, namesOf(p), "asset Item secret-plans")
	assert.Equal(t, 7, p.All)
	p = ValuePage{}
	s.read(stranger, http.MethodGet, harbor, "", &p)
	assert.Empty(t, p.Items)
	assert.Equal(t, 0, p.All)
	assert.Empty(t, p.Values[0].Text)

	use := portal + "attribute-values-in-use?attribute=client-project.billing-code"
	var v ValuesInUse
	s.read(lead, http.MethodGet, use, "", &v)
	require.Len(t, v.Items, 2)
	assert.Equal(t, []any{"OPS-4120", "Harbor Street", 8}, []any{v.Items[0].Value, v.Items[0].Project, v.Items[0].Count})
	assert.Equal(t, []any{"OPS-4121", "Old Mill", 3}, []any{v.Items[1].Text, v.Items[1].Project, v.Items[1].Count})
	s.read(lead, http.MethodGet, use+"&sub_projects=false&q=harbor", "", &v)
	assert.Equal(t, []int{1, 5}, []int{v.Total, v.Items[0].Count})
	s.read(member, http.MethodGet, use, "", &v)
	require.Len(t, v.Items, 1, "Old Mill's code is not the member's to see")
	assert.Equal(t, 7, v.Items[0].Count)
	s.read(stranger, http.MethodGet, use, "", &v)
	assert.Empty(t, v.Items)
	gone, _ := s.do(member, http.MethodGet, portal+"attribute-values-in-use?attribute=client-project.nothing", "")
	leads, _ := s.do(member, http.MethodGet, portal+"attribute-values-in-use?attribute=client-project.rate", "")
	assert.Equal(t, []int{http.StatusBadRequest, http.StatusBadRequest}, []int{gone, leads}, "for Leads alone and not there read alike")
}

// TestLabelsInUseAreTheOnesOneReadsRealDB (#3328): beside the entries of
// projects the caller opens, the most used first.
func TestLabelsInUseAreTheOnesOneReadsRealDB(t *testing.T) {
	s, _ := realServer(t)
	for id, phones := range map[string]string{
		"prj_h": `[{"value":"+15550100","label":"Office"},{"value":"+15550101","label":"Mobile"}]`,
		"prj_m": `[{"value":"+15550102","label":"Office"},{"value":"+15550103","label":"Boathouse"}]`,
	} {
		code, body := s.do(lead, http.MethodPatch, portal+"item-attributes?kind=project&id="+id, `{"attributes":{"client-project":{"phone-numbers":`+phones+`}}}`)
		require.Equal(t, http.StatusOK, code, body)
	}
	use := portal + "attribute-labels-in-use?attribute=client-project.phone-numbers"
	for who, want := range map[string][]string{lead: {"Office", "Boathouse", "Mobile"}, member: {"Mobile", "Office"}, stranger: {}} {
		var got LabelsInUse
		s.read(who, http.MethodGet, use, "", &got)
		assert.Equal(t, want, got.Labels, who)
	}
	code, _ := s.do(member, http.MethodGet, portal+"attribute-labels-in-use?attribute=client-project.rate", "")
	assert.Equal(t, http.StatusBadRequest, code)
}
