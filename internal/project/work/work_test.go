package work

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attributetest"
	"github.com/txn2/mcp-data-platform/internal/project"
)

// tree is projects A with A1 below it, and B, each with links.
type projects struct {
	project.Repo
	err error
}

var (
	everyProject = []project.Project{
		{ID: "a", Name: "Acme", Status: project.StatusActive},
		{ID: "a1", Name: "Acme booking", ParentID: "a", Status: project.StatusActive},
		{ID: "b", Name: "Beta", Status: project.StatusArchived},
	}
	links = []project.Link{
		{ProjectID: "a", Kind: "site", ItemID: "acme-web"},
		{ProjectID: "a", Kind: "asset", ItemID: "logo"},
		{ProjectID: "a1", Kind: "application", ItemID: "booking"},
		{ProjectID: "a1", Kind: "site", ItemID: "acme-web"},
		{ProjectID: "a", Kind: project.KindSecret, ItemID: "registrar-login"},
		{ProjectID: "a", Kind: "asset", ItemID: "private"},
		{ProjectID: "b", Kind: "site", ItemID: "beta-web"},
	}
	// teams is the projects each person is on: what is above reaches below.
	teams = map[string]map[string]string{
		"lead@example.com":   {"a": project.RoleLead, "b": project.RoleLead},
		"member@example.com": {"a": project.RoleMember},
		"below@example.com":  {"a1": project.RoleMember},
	}
)

func (r projects) All(context.Context) ([]project.Project, error) { return everyProject, r.err }

func (r projects) Visible(_ context.Context, email string, _ []string) ([]project.Project, error) {
	out := []project.Project{}
	for _, p := range everyProject {
		if teams[email][p.ID] != "" || teams[email][p.ParentID] != "" {
			out = append(out, p)
		}
	}
	return out, r.err
}

func (r projects) Members(_ context.Context, ids []string) (map[string][]project.Member, error) {
	out := map[string][]project.Member{}
	for email, roles := range teams {
		for id, role := range roles {
			if slices.Contains(ids, id) {
				out[id] = append(out[id], project.Member{Email: email, Role: role})
			}
		}
	}
	return out, r.err
}

func (r projects) Chain(_ context.Context, id string) ([]string, error) {
	if id == "a1" {
		return []string{"a1", "a"}, r.err
	}
	return []string{id}, r.err
}

func (r projects) Get(_ context.Context, id string) (*project.Project, error) {
	for _, p := range everyProject {
		if p.ID == id {
			return &p, r.err
		}
	}
	return nil, project.ErrNotFound
}

func (r projects) Links(_ context.Context, ids []string) ([]project.Link, error) {
	out := []project.Link{}
	for _, l := range links {
		if slices.Contains(ids, l.ProjectID) {
			out = append(out, l)
		}
	}
	return out, r.err
}

// items opens everything but what is private.
type items struct{}

func (items) Resolve(_ context.Context, actor project.Actor, kind string, ids []string) (map[string]project.Item, error) {
	out := map[string]project.Item{}
	for _, id := range ids {
		if id != "private" || actor.Admin {
			out[id] = project.Item{Kind: kind, ID: id, Name: id}
		}
	}
	return out, nil
}

type rules struct{ svc *project.Service }

func (r rules) Levels(ctx context.Context, who attribute.Who, kind string, ids []string) (map[string]attribute.Level, error) {
	if kind == attribute.KindProject {
		return r.svc.AttributeLevels(ctx, project.Actor(who), ids)
	}
	out := map[string]attribute.Level{}
	for _, id := range ids {
		if who.Admin || id != "private" {
			out[id] = attribute.Read
		}
	}
	return out, nil
}

func (r rules) Every(ctx context.Context, _ string) ([]string, error) { return r.svc.EveryID(ctx) }

var (
	ctx    = context.Background()
	admin  = project.Actor{Email: "admin@example.com", Admin: true}
	lead   = project.Actor{Email: "lead@example.com"}
	member = project.Actor{Email: "member@example.com"}
	below  = project.Actor{Email: "below@example.com"}
	nobody = project.Actor{Email: "nobody@example.com"}
)

// finder holds ACME-2041 on project A and on an asset and a private asset
// linked to nothing that holds it, and ACME-2042 on B.
func finder(t *testing.T) *Finder {
	t.Helper()
	svc := &project.Service{Repo: projects{}, Items: items{}}
	attributes, _ := attributetest.Service(t, rules{svc})
	svc.Attributes = attributes
	for _, v := range [][3]string{
		{"project", "a", `{"billing-code": "ACME-2041", "rate": "185 USD", "start": "2026-11-03"}`},
		{"project", "b", `{"billing-code": "ACME-2042"}`},
		{"asset", "alone", `{"billing-code": "ACME-2041"}`},
		{"asset", "private", `{"billing-code": "ACME-2041"}`},
		{"asset", "logo", `{"start": "2026-11-03"}`},
	} {
		p, err := attributes.PlanNew(ctx, attributetest.Admin, v[0], v[1], attribute.Edit{AddGroup: "client-project", Attributes: json.RawMessage(`{"client-project": ` + v[2] + `}`)})
		require.NoError(t, err)
		require.NoError(t, p.Write(ctx))
	}
	return &Finder{Projects: svc, Attributes: attributes}
}

func terms(t *testing.T, f *Finder, who project.Actor, filter string) []attribute.Term {
	t.Helper()
	out, err := f.Attributes.Filter(ctx, attribute.Who(who), json.RawMessage(filter))
	require.NoError(t, err)
	return out
}

// said is each item found with how it matched, sorted.
func said(found map[string][]Item) []string {
	out := []string{}
	for kind, list := range found {
		for _, it := range list {
			line := []string{kind + " " + it.ID}
			for _, r := range it.Reasons {
				line = append(line, r.Says())
			}
			out = append(out, strings.Join(line, " | "))
		}
	}
	slices.Sort(out)
	return out
}

const code = `{"client-project.billing-code": "acme-2041"}`

// TestWork: the projects holding a value, everything linked to them and to the
// projects below them, and the items holding it themselves, each with how it
// is there; nothing of another code, and nothing its reader cannot open.
func TestWork(t *testing.T) {
	f := finder(t)
	got, err := f.Work(ctx, member, Query{Terms: terms(t, f, member, code), Sub: true})
	require.NoError(t, err)
	assert.Equal(t, []string{
		"application booking | Billing code ACME-2041, through Acme booking",
		"asset alone | Billing code ACME-2041",
		"asset logo | Billing code ACME-2041, through Acme",
		"project a | Billing code ACME-2041",
		"project a1 | Billing code ACME-2041, through Acme",
		"site acme-web | Billing code ACME-2041, through Acme | Billing code ACME-2041, through Acme booking",
	}, said(got))

	got, err = f.Work(ctx, member, Query{Terms: terms(t, f, member, code), Kinds: []string{"application", "project"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"project a | Billing code ACME-2041"}, said(got), "without sub-projects")

	// Someone on A1 alone does not see A hold the value, so nothing is there
	// through it, though the site and the application are theirs to open.
	for _, who := range []project.Actor{below, nobody} {
		got, err = f.Work(ctx, who, Query{Terms: terms(t, f, who, code), Sub: true})
		require.NoError(t, err)
		assert.Equal(t, []string{"asset alone | Billing code ACME-2041"}, said(got), who.Email)
	}
	got, err = f.Work(ctx, admin, Query{Terms: terms(t, f, admin, code), Sub: true, Kinds: []string{"asset"}})
	require.NoError(t, err)
	assert.Contains(t, said(got), "asset private | Billing code ACME-2041 | Billing code ACME-2041, through Acme")
}

// TestWork_SeveralFilters: every filter holds, whichever way each does.
func TestWork_SeveralFilters(t *testing.T) {
	f := finder(t)
	got, err := f.Work(ctx, lead, Query{Terms: terms(t, f, lead, `{"client-project.billing-code": "ACME-2041", "client-project.start": "2026-11-03"}`), Sub: true, Kinds: []string{"asset"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"asset logo | Billing code ACME-2041, through Acme | Start 2026-11-03 | Start 2026-11-03, through Acme"}, said(got))
	got, err = f.Work(ctx, lead, Query{})
	require.NoError(t, err)
	assert.Empty(t, got)
}

// TestIDs: what a list's filter keeps, and a managers-only one refused.
func TestIDs(t *testing.T) {
	f := finder(t)
	ids, err := f.IDs(ctx, member, "site", json.RawMessage(code))
	require.NoError(t, err)
	assert.Equal(t, []string{"acme-web"}, ids)
	ids, err = f.IDs(ctx, lead, "site", json.RawMessage(`{"client-project.rate": "185 USD"}`))
	require.NoError(t, err)
	assert.Equal(t, []string{"acme-web"}, ids)
	_, err = f.IDs(ctx, member, "site", json.RawMessage(`{"client-project.rate": "185 USD"}`))
	require.Error(t, err)
}

// TestForValue: what a value a search found reaches.
func TestForValue(t *testing.T) {
	f := finder(t)
	held, err := f.Attributes.Found(ctx, attribute.Who(member), "acme-2041", 10)
	require.NoError(t, err)
	got, err := f.ForValue(ctx, member, held)
	require.NoError(t, err)
	assert.Len(t, said(got), 6)
}

// TestStoreDown: an error is answered, never an empty list.
func TestStoreDown(t *testing.T) {
	f := finder(t)
	q := Query{Terms: terms(t, f, member, code), Sub: true}
	f.Projects.Repo = projects{err: errors.New("down")}
	_, err := f.Work(ctx, member, q)
	require.Error(t, err)
	_, err = f.ForValue(ctx, member, nil)
	require.Error(t, err)
	_, err = f.IDs(ctx, member, "site", json.RawMessage(code))
	require.Error(t, err)
	f.Projects.Repo, f.Projects.Items = projects{}, nil
	got, err := f.Work(ctx, member, q)
	require.NoError(t, err)
	assert.Len(t, said(got), 2, "with no item reader, the projects alone")
}

// TestSecretsAreNotFoundByAttribute (#3158): a secret linked to a project
// holding a value is never an answer, so no list of ids names one.
func TestSecretsAreNotFoundByAttribute(t *testing.T) {
	f := finder(t)
	for _, who := range []project.Actor{member, lead, admin} {
		ids, err := f.IDs(ctx, who, project.KindSecret, json.RawMessage(code))
		require.NoError(t, err)
		assert.Empty(t, ids, who.Email)
		got, err := f.Work(ctx, who, Query{Terms: terms(t, f, who, code), Sub: true})
		require.NoError(t, err)
		assert.NotContains(t, got, project.KindSecret)
	}
}
